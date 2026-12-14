package orchestrator

import (
	"context"
	"fmt"
	"math/big"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	config "github.com/mezonai/mmn-tx-explorer/indexer/configs"
	"github.com/mezonai/mmn-tx-explorer/indexer/internal/common"
	"github.com/mezonai/mmn-tx-explorer/indexer/internal/metrics"
	"github.com/mezonai/mmn-tx-explorer/indexer/internal/publisher"
	"github.com/mezonai/mmn-tx-explorer/indexer/internal/rpc"
	"github.com/mezonai/mmn-tx-explorer/indexer/internal/storage"
	"github.com/rs/zerolog/log"
)

const DefaultCommitterTriggerInterval = 2000
const DefaultBlocksPerCommit = 1000
const ParallelPublisherMode = "parallel"

type Committer struct {
	triggerIntervalMs  int
	blocksPerCommit    int
	storage            storage.IStorage
	commitFromBlock    *big.Int
	rpc                rpc.IRPCClient
	lastCommittedBlock atomic.Uint64
	lastPublishedBlock atomic.Uint64
	publisher          *publisher.Publisher
	workMode           WorkMode
	workModeChan       chan WorkMode
	validator          *Validator
	// guards to prevent goroutine piling for cleanup/publish
	cleanupRunning atomic.Bool
	publishRunning atomic.Bool
}

type CommitterOption func(*Committer)

func WithCommitterWorkModeChan(ch chan WorkMode) CommitterOption {
	return func(c *Committer) {
		c.workModeChan = ch
	}
}

func WithValidator(validator *Validator) CommitterOption {
	return func(c *Committer) {
		c.validator = validator
	}
}

func NewCommitter(rpcClient rpc.IRPCClient, store storage.IStorage, opts ...CommitterOption) *Committer {
	triggerInterval := config.Cfg.Committer.Interval
	if triggerInterval == 0 {
		triggerInterval = DefaultCommitterTriggerInterval
	}
	blocksPerCommit := config.Cfg.Committer.BlocksPerCommit
	if blocksPerCommit == 0 {
		blocksPerCommit = DefaultBlocksPerCommit
	}

	commitFromBlock := big.NewInt(int64(config.Cfg.Committer.FromBlock))
	committer := &Committer{
		triggerIntervalMs: triggerInterval,
		blocksPerCommit:   blocksPerCommit,
		storage:           store,
		commitFromBlock:   commitFromBlock,
		rpc:               rpcClient,
		publisher:         publisher.GetInstance(),
		workMode:          "",
	}
	cfb := commitFromBlock.Uint64()
	committer.lastCommittedBlock.Store(cfb)
	committer.lastPublishedBlock.Store(cfb)

	for _, opt := range opts {
		opt(committer)
	}

	return committer
}

func (c *Committer) Start(ctx context.Context) {
	interval := time.Duration(c.triggerIntervalMs) * time.Millisecond

	log.Debug().Msgf("Committer running")
	chainID := c.rpc.GetChainID()

	latestCommittedBlockNumber, err := c.getEffectiveLastCommittedBlock(chainID)
	if err != nil {
		// It's okay to fail silently here; this value is only used for staging cleanup and
		// the worker loop will eventually correct the state and delete as needed.
		log.Error().Msgf("Error getting latest committed block number: %v", err)
	} else if latestCommittedBlockNumber != nil && latestCommittedBlockNumber.Sign() > 0 {
		c.lastCommittedBlock.Store(latestCommittedBlockNumber.Uint64())
	}

	lastPublished, err := c.storage.StagingStorage.GetLastPublishedBlockNumber(chainID)
	switch {
	case err != nil:
		// It's okay to fail silently here; it's only used for staging cleanup and will be
		// corrected by the worker loop.
		log.Error().Err(err).Msg("failed to get last published block number")
	case lastPublished != nil && lastPublished.Sign() > 0:
		c.lastPublishedBlock.Store(lastPublished.Uint64())
	default:
		c.lastPublishedBlock.Store(c.lastCommittedBlock.Load())
	}

	c.cleanupProcessedStagingBlocks()

	if config.Cfg.Publisher.Mode == ParallelPublisherMode {
		var wg sync.WaitGroup
		publishInterval := interval / 2
		if publishInterval <= 0 {
			publishInterval = interval
		}
		wg.Add(2)
		go func() {
			defer wg.Done()
			c.runPublishLoop(ctx, publishInterval)
		}()
		// allow the publisher to start before the committer
		time.Sleep(publishInterval)
		go func() {
			defer wg.Done()
			c.runCommitLoop(ctx, interval)
		}()
		<-ctx.Done()
		wg.Wait()
		log.Info().Msg("Committer shutting down")
		err = c.publisher.Close()
		if err != nil {
			log.Error().Err(err).Msg("Failed to close publisher")
		}
		return
	}

	c.runCommitLoop(ctx, interval)
	log.Info().Msg("Committer shutting down")
	err = c.publisher.Close()
	if err != nil {
		log.Error().Err(err).Msg("Failed to close publisher")
	}
}

func (c *Committer) runCommitLoop(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case workMode := <-c.workModeChan:
			if workMode != c.workMode && workMode != "" {
				log.Info().Msgf("Committer work mode changing from %s to %s", c.workMode, workMode)
				c.workMode = workMode
			}
		case <-ticker.C:
			if c.workMode == "" {
				log.Debug().Msg("Committer work mode not set, skipping commit")
				continue
			}
			if err := c.runCommitCycle(ctx); err != nil {
				log.Error().Err(err).Msg("Error in commit cycle")
			}
		}
	}
}

func (c *Committer) runCommitCycle(ctx context.Context) error {
	blocksToCommit, err := c.getBlockNumbersToCommit(ctx)
	if err != nil {
		return fmt.Errorf("error determining blocks to commit: %w", err)
	}
	if len(blocksToCommit) == 0 {
		return nil
	}

	blockDataToCommit, err := c.getSequentialBlockData(ctx, blocksToCommit)
	if err != nil {
		return fmt.Errorf("error getting block data to commit: %w", err)
	}
	if blockDataToCommit == nil {
		log.Debug().Msg("No block data ready to commit")
		return nil
	}

	if len(blockDataToCommit) > 0 {
		if err := c.commit(blockDataToCommit); err != nil {
			return fmt.Errorf("error committing blocks: %w", err)
		}
	}

	scannedEnd := blocksToCommit[len(blocksToCommit)-1]
	if err := c.advanceCommittedCursor(scannedEnd); err != nil {
		return fmt.Errorf("error advancing committed cursor: %w", err)
	}
	return nil
}

func (c *Committer) getEffectiveLastCommittedBlock(chainID *big.Int) (*big.Int, error) {
	maxMain, err := c.storage.MainStorage.GetMaxBlockNumber(chainID)
	if err != nil {
		return nil, err
	}
	if maxMain == nil {
		maxMain = big.NewInt(0)
	}

	if c.storage.OrchestratorStorage != nil {
		cursor, cErr := c.storage.OrchestratorStorage.GetLastCommittedBlockNumber(chainID)
		if cErr != nil {
			log.Warn().Err(cErr).Msg("Error getting last committed block cursor, falling back to main storage max")
		} else if cursor != nil && cursor.Cmp(maxMain) > 0 {
			return cursor, nil
		}
	}
	return maxMain, nil
}

func (c *Committer) advanceCommittedCursor(endBlock *big.Int) error {
	if endBlock == nil {
		return nil
	}
	if c.storage.OrchestratorStorage != nil {
		if err := c.storage.OrchestratorStorage.SetLastCommittedBlockNumber(c.rpc.GetChainID(), endBlock); err != nil {
			return err
		}
	}
	endUint := endBlock.Uint64()
	if endUint > c.lastCommittedBlock.Load() {
		c.lastCommittedBlock.Store(endUint)
	}
	metrics.LastCommittedBlock.Set(float64(endBlock.Int64()))
	c.triggerCleanup()
	return nil
}

func (c *Committer) runPublishLoop(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if c.workMode == "" {
				log.Debug().Msg("Committer work mode not set, skipping publish")
				continue
			}
			if err := c.publish(ctx); err != nil {
				log.Error().Err(err).Msg("Error publishing blocks")
			}
		}
	}
}

func (c *Committer) cleanupProcessedStagingBlocks() {
	committed := c.lastCommittedBlock.Load()
	published := c.lastPublishedBlock.Load()
	if published == 0 || committed == 0 {
		return
	}
	limit := committed
	if published < limit {
		limit = published
	}
	if limit == 0 {
		return
	}
	chainID := c.rpc.GetChainID()
	blockNumber := new(big.Int).SetUint64(limit)
	stagingDeleteStart := time.Now()
	if err := c.storage.StagingStorage.DeleteOlderThan(chainID, blockNumber); err != nil {
		log.Error().Err(err).Msg("Failed to delete staging data")
		return
	}
	log.Debug().Str("metric", "staging_delete_duration").Msgf("StagingStorage.DeleteOlderThan duration: %f", time.Since(stagingDeleteStart).Seconds())
	metrics.StagingDeleteDuration.Observe(time.Since(stagingDeleteStart).Seconds())
}

// triggerCleanup ensures only one cleanup runs at a time to avoid goroutine piling
func (c *Committer) triggerCleanup() {
	if c.cleanupRunning.CompareAndSwap(false, true) {
		go func() {
			defer c.cleanupRunning.Store(false)
			c.cleanupProcessedStagingBlocks()
		}()
	}
}

// asyncPublishDefault guards the fire-and-forget publish in default mode to prevent piling
func (c *Committer) asyncPublishDefault(blockData []common.BlockData, highest uint64) {
	if c.publishRunning.CompareAndSwap(false, true) {
		go func() {
			defer c.publishRunning.Store(false)
			if err := c.publisher.PublishBlockData(blockData); err != nil {
				log.Error().Err(err).Msg("Failed to publish block data to kafka")
				return
			}
			c.lastPublishedBlock.Store(highest)
			c.triggerCleanup()
		}()
	} else {
		log.Debug().Msg("Publish already running, skipping new publish trigger")
	}
}

func (c *Committer) getBlockNumbersToCommit(ctx context.Context) ([]*big.Int, error) {
	startTime := time.Now()
	defer func() {
		log.Debug().Str("metric", "get_block_numbers_to_commit_duration").Msgf("getBlockNumbersToCommit duration: %f", time.Since(startTime).Seconds())
		metrics.GetBlockNumbersToCommitDuration.Observe(time.Since(startTime).Seconds())
	}()

	chainID := c.rpc.GetChainID()
	latestCommittedBlockNumber, err := c.getEffectiveLastCommittedBlock(chainID)
	log.Debug().Msgf("Committer found this max block number: %s", latestCommittedBlockNumber.String())
	if err != nil {
		return nil, err
	}

	if latestCommittedBlockNumber.Sign() == 0 {
		// If no blocks have been committed yet, start from the fromBlock specified in the config
		latestCommittedBlockNumber = new(big.Int).Sub(c.commitFromBlock, big.NewInt(1))
	} else {
		lastCommitted := new(big.Int).SetUint64(c.lastCommittedBlock.Load())
		if latestCommittedBlockNumber.Cmp(lastCommitted) < 0 {
			log.Warn().Msgf("Max block in storage (%s) is less than last committed block in memory (%s).", latestCommittedBlockNumber.String(), lastCommitted.String())
			return []*big.Int{}, nil
		}
	}

	startBlock := new(big.Int).Add(latestCommittedBlockNumber, big.NewInt(1))
	endBlock, err := c.getBlockToCommitUntil(ctx, latestCommittedBlockNumber)
	if err != nil {
		return nil, fmt.Errorf("error getting block to commit until: %v", err)
	}

	// In backfill mode, never scan ahead of what the Poller has already polled into staging.
	if c.workMode == WorkModeBackfill && c.storage.OrchestratorStorage != nil {
		pollerCursor, pErr := c.storage.OrchestratorStorage.GetLastPolledBlockNumber(chainID)
		if pErr != nil {
			return nil, fmt.Errorf("error getting poller cursor in backfill mode: %w", pErr)
		}
		if pollerCursor == nil || pollerCursor.Sign() <= 0 {
			log.Debug().Msg("Poller cursor not initialized yet in backfill mode, waiting for poller")
			return []*big.Int{}, nil
		}
		if pollerCursor.Cmp(endBlock) < 0 {
			endBlock = pollerCursor
			if endBlock.Cmp(startBlock) < 0 {
				return []*big.Int{}, nil
			}
		}
	}

	blockCount := new(big.Int).Sub(endBlock, startBlock).Int64() + 1
	if blockCount < 0 {
		return []*big.Int{}, fmt.Errorf("more blocks have been committed than the RPC has available - possible chain reset")
	}
	if blockCount == 0 {
		return []*big.Int{}, nil
	}
	blockNumbers := make([]*big.Int, blockCount)
	for i := int64(0); i < blockCount; i++ {
		blockNumber := new(big.Int).Add(startBlock, big.NewInt(i))
		blockNumbers[i] = blockNumber
	}
	return blockNumbers, nil
}

func (c *Committer) getBlockNumbersToPublish(ctx context.Context) ([]*big.Int, error) {
	latestPublishedBlockNumber, err := c.storage.StagingStorage.GetLastPublishedBlockNumber(c.rpc.GetChainID())
	log.Debug().Msgf("Committer found this last published block number in staging storage: %s", latestPublishedBlockNumber.String())
	if err != nil {
		return nil, err
	}

	if latestPublishedBlockNumber.Sign() == 0 {
		// If no blocks have been committed yet, start from the fromBlock specified in the config
		latestPublishedBlockNumber = new(big.Int).Sub(c.commitFromBlock, big.NewInt(1))
	} else {
		lastPublished := new(big.Int).SetUint64(c.lastPublishedBlock.Load())
		if latestPublishedBlockNumber.Cmp(lastPublished) < 0 {
			log.Warn().Msgf("Max block in storage (%s) is less than last published block in memory (%s).", latestPublishedBlockNumber.String(), lastPublished.String())
			return []*big.Int{}, nil
		}
	}

	startBlock := new(big.Int).Add(latestPublishedBlockNumber, big.NewInt(1))
	endBlock, err := c.getBlockToCommitUntil(ctx, latestPublishedBlockNumber)
	if err != nil {
		return nil, fmt.Errorf("error getting block to commit until: %v", err)
	}

	blockCount := new(big.Int).Sub(endBlock, startBlock).Int64() + 1
	if blockCount < 0 {
		return []*big.Int{}, fmt.Errorf("more blocks have been committed than the RPC has available - possible chain reset")
	}
	if blockCount == 0 {
		return []*big.Int{}, nil
	}
	blockNumbers := make([]*big.Int, blockCount)
	for i := int64(0); i < blockCount; i++ {
		blockNumber := new(big.Int).Add(startBlock, big.NewInt(i))
		blockNumbers[i] = blockNumber
	}
	return blockNumbers, nil
}

func (c *Committer) getBlockToCommitUntil(ctx context.Context, latestCommittedBlockNumber *big.Int) (*big.Int, error) {
	untilBlock := new(big.Int).Add(latestCommittedBlockNumber, big.NewInt(int64(c.blocksPerCommit)))
	if c.workMode == WorkModeBackfill {
		return untilBlock, nil
	} else {
		// get latest block from RPC and if that's less than until block, return that
		latestBlock, err := c.rpc.GetLatestBlockNumber(ctx)
		if err != nil {
			return nil, fmt.Errorf("error getting latest block from RPC: %v", err)
		}
		if latestBlock.Cmp(untilBlock) < 0 {
			log.Debug().Msgf("Committing until latest block: %s", latestBlock.String())
			return latestBlock, nil
		}
		return untilBlock, nil
	}
}

func (c *Committer) fetchBlockData(ctx context.Context, blockNumbers []*big.Int) ([]common.BlockData, error) {
	if c.workMode == WorkModeBackfill {
		startTime := time.Now()
		chainID := c.rpc.GetChainID()
		blocksData, err := c.storage.StagingStorage.GetStagingData(&storage.QueryFilter{BlockNumbers: blockNumbers, ChainID: chainID})
		log.Debug().Str("metric", "get_staging_data_duration").Msgf("StagingStorage.GetStagingData duration: %f", time.Since(startTime).Seconds())
		metrics.GetStagingDataDuration.Observe(time.Since(startTime).Seconds())

		if err != nil {
			return nil, fmt.Errorf("error fetching blocks to commit: %v", err)
		}
		if len(blocksData) == 0 {
			if c.storage.OrchestratorStorage != nil {
				pollerCursor, pErr := c.storage.OrchestratorStorage.GetLastPolledBlockNumber(chainID)
				if pErr == nil && pollerCursor != nil && pollerCursor.Cmp(blockNumbers[len(blockNumbers)-1]) >= 0 {
					// Poller already scanned this entire range and all slots were empty.
					return []common.BlockData{}, nil
				}
			}
			log.Warn().Msgf("Committer didn't find the following range in staging: %v - %v", blockNumbers[0].Int64(), blockNumbers[len(blockNumbers)-1].Int64())
			c.handleMissingStagingData(ctx, blockNumbers)
			return nil, nil
		}
		return blocksData, nil
	} else {
		poller := NewBoundlessPoller(c.rpc, c.storage)
		blocksData, failedResults := poller.PollWithoutSaving(ctx, blockNumbers)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if len(failedResults) > 0 {
			return nil, fmt.Errorf("poller error on %d blocks: %v", len(failedResults), failedResults[0].Error)
		}
		if blocksData == nil {
			return []common.BlockData{}, nil
		}
		return blocksData, nil
	}
}

func (c *Committer) getSequentialBlockData(ctx context.Context, blockNumbers []*big.Int) ([]common.BlockData, error) {
	blocksData, err := c.fetchBlockData(ctx, blockNumbers)
	if err != nil {
		return nil, err
	}
	if blocksData == nil {
		return nil, nil
	}
	if len(blocksData) == 0 {
		return []common.BlockData{}, nil
	}

	if c.validator != nil {
		validBlocks, invalidBlocks, err := c.validator.ValidateBlocks(blocksData)
		if err != nil {
			return nil, err
		}
		if len(invalidBlocks) > 0 {
			log.Warn().Msgf("Found %d invalid blocks in commit batch (valid=%d), aborting batch to avoid advancing cursor past invalid blocks", len(invalidBlocks), len(validBlocks))
			return nil, fmt.Errorf("validation failed for %d blocks in commit batch", len(invalidBlocks))
		}
		blocksData = validBlocks
	}

	if len(blocksData) == 0 {
		return nil, nil
	}

	// Sort blocks by block number and deduplicate; sparse gaps (empty slots) are expected.
	sort.Slice(blocksData, func(i, j int) bool {
		return blocksData[i].Block.Number.Cmp(blocksData[j].Block.Number) < 0
	})

	dedupedBlockData := make([]common.BlockData, 0, len(blocksData))
	dedupedBlockData = append(dedupedBlockData, blocksData[0])
	for i := 1; i < len(blocksData); i++ {
		if blocksData[i].Block.Number.Cmp(blocksData[i-1].Block.Number) == 0 {
			// Duplicate block, skip -- might happen if block has been polled multiple times
			continue
		}
		dedupedBlockData = append(dedupedBlockData, blocksData[i])
	}

	return dedupedBlockData, nil
}

func (c *Committer) getSequentialBlockDataToCommit(ctx context.Context) ([]common.BlockData, error) {
	blocksToCommit, err := c.getBlockNumbersToCommit(ctx)
	if err != nil {
		return nil, fmt.Errorf("error determining blocks to commit: %v", err)
	}
	if len(blocksToCommit) == 0 {
		return nil, nil
	}
	return c.getSequentialBlockData(ctx, blocksToCommit)
}

func (c *Committer) getSequentialBlockDataToPublish(ctx context.Context) ([]common.BlockData, error) {
	blocksToPublish, err := c.getBlockNumbersToPublish(ctx)
	if err != nil {
		return nil, fmt.Errorf("error determining blocks to commit: %v", err)
	}
	if len(blocksToPublish) == 0 {
		return nil, nil
	}
	return c.getSequentialBlockData(ctx, blocksToPublish)
}

// TODO: If publisher.mode=parallel is ever enabled with sparse empty blocks, clamp publish
// ranges to pollerCursor in backfill mode and advance SetLastPublishedBlockNumber across
// confirmed all-empty ranges so parallel publishing does not stall. Production uses mode=default.
func (c *Committer) publish(ctx context.Context) error {
	blockData, err := c.getSequentialBlockDataToPublish(ctx)
	if err != nil {
		return err
	}
	if len(blockData) == 0 {
		return nil
	}

	if err := c.publisher.PublishBlockData(blockData); err != nil {
		return err
	}

	chainID := c.rpc.GetChainID()
	highest := blockData[len(blockData)-1].Block.Number
	if err := c.storage.StagingStorage.SetLastPublishedBlockNumber(chainID, highest); err != nil {
		return err
	}
	c.lastPublishedBlock.Store(highest.Uint64())
	c.triggerCleanup()
	return nil
}

func (c *Committer) commit(blockData []common.BlockData) error {
	blockNumbers := make([]*big.Int, len(blockData))
	highestBlock := blockData[0].Block
	for i := range blockData {
		block := &blockData[i]
		blockNumbers[i] = block.Block.Number
		if block.Block.Number.Cmp(highestBlock.Number) > 0 {
			highestBlock = block.Block
		}
	}
	log.Info().Msgf("Committing %d blocks", len(blockNumbers))
	mainStorageStart := time.Now()
	if err := c.storage.MainStorage.InsertBlockData(blockData); err != nil {
		log.Error().Err(err).Msgf("Failed to commit blocks: %v", blockNumbers)
		return fmt.Errorf("error saving data to main storage: %v", err)
	}
	log.Info().Str("metric", "main_storage_insert_duration").Msgf("MainStorage.InsertBlockData duration: %f", time.Since(mainStorageStart).Seconds())
	metrics.MainStorageInsertDuration.Observe(time.Since(mainStorageStart).Seconds())

	if config.Cfg.Publisher.Mode == "default" {
		highest := highestBlock.Number.Uint64()
		c.asyncPublishDefault(blockData, highest)
	}

	c.lastCommittedBlock.Store(highestBlock.Number.Uint64())
	c.triggerCleanup()

	// Update metrics for successful commits
	metrics.SuccessfulCommits.Add(float64(len(blockData)))
	metrics.LastCommittedBlock.Set(float64(highestBlock.Number.Int64()))
	metrics.CommitterLagInSeconds.Set(float64(time.Since(highestBlock.Timestamp).Seconds()))
	return nil
}

func (c *Committer) handleGap(ctx context.Context, expectedStartBlockNumber *big.Int, actualFirstBlock *common.Block) error {
	// increment the gap counter in prometheus
	metrics.GapCounter.Inc()
	// record the first missed block number in prometheus
	metrics.MissedBlockNumbers.Set(float64(expectedStartBlockNumber.Int64()))

	if c.workMode == WorkModeLive {
		log.Debug().Msgf("Skipping gap handling in live mode. Expected block %s, actual first block %s", expectedStartBlockNumber.String(), actualFirstBlock.Number.String())
		return nil
	}

	poller := NewBoundlessPoller(c.rpc, c.storage)

	missingBlockCount := new(big.Int).Sub(actualFirstBlock.Number, expectedStartBlockNumber).Int64()
	log.Debug().Msgf("Detected %d missing blocks between blocks %s and %s", missingBlockCount, expectedStartBlockNumber.String(), actualFirstBlock.Number.String())
	if missingBlockCount > poller.blocksPerPoll {
		log.Debug().Msgf("Limiting polling missing blocks to %d blocks due to config", poller.blocksPerPoll)
		missingBlockCount = poller.blocksPerPoll
	}
	missingBlockNumbers := make([]*big.Int, missingBlockCount)
	for i := int64(0); i < missingBlockCount; i++ {
		missingBlockNumber := new(big.Int).Add(expectedStartBlockNumber, big.NewInt(i))
		missingBlockNumbers[i] = missingBlockNumber
	}

	log.Debug().Msgf("Polling %d blocks while handling gap: %v", len(missingBlockNumbers), missingBlockNumbers)
	blockData, failedResults := poller.PollWithoutSaving(ctx, missingBlockNumbers)
	if ctx.Err() == nil && (len(blockData) > 0 || len(failedResults) > 0) {
		_ = poller.StageResults(blockData, failedResults)
	}
	return fmt.Errorf("first block number (%s) in commit batch does not match expected (%s)", actualFirstBlock.Number.String(), expectedStartBlockNumber.String())
}

func (c *Committer) handleMissingStagingData(ctx context.Context, blocksToCommit []*big.Int) {
	// Checks if there are any blocks in staging after the current range end
	lastStagedBlockNumber, err := c.storage.StagingStorage.GetLastStagedBlockNumber(c.rpc.GetChainID(), blocksToCommit[len(blocksToCommit)-1], big.NewInt(0))
	if err != nil {
		log.Error().Err(err).Msg("Error checking staged data for missing range")
		return
	}
	if lastStagedBlockNumber == nil || lastStagedBlockNumber.Sign() <= 0 {
		log.Debug().Msgf("Committer is caught up with staging. No need to poll for missing blocks.")
		return
	}
	log.Debug().Msgf("Detected missing blocks in staging data starting from %s.", blocksToCommit[0].String())

	poller := NewBoundlessPoller(c.rpc, c.storage)
	blocksToPoll := blocksToCommit
	if len(blocksToCommit) > int(poller.blocksPerPoll) {
		blocksToPoll = blocksToCommit[:int(poller.blocksPerPoll)]
	}
	blockData, failedResults := poller.PollWithoutSaving(ctx, blocksToPoll)
	if ctx.Err() == nil && (len(blockData) > 0 || len(failedResults) > 0) {
		_ = poller.StageResults(blockData, failedResults)
	}
	log.Debug().Msgf("Polled %d blocks due to committer detecting them as missing. Range: %s - %s", len(blocksToPoll), blocksToPoll[0].String(), blocksToPoll[len(blocksToPoll)-1].String())
}
