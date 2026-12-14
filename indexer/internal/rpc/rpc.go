package rpc

import (
	"context"
	"fmt"
	"math/big"

	config "github.com/mezonai/mmn-tx-explorer/indexer/configs"
	"github.com/mezonai/mmn-tx-explorer/indexer/internal/common"
	pb "github.com/mezonai/mmn-tx-explorer/indexer/proto"
	"github.com/rs/zerolog/log"
)

type GetFullBlockResult struct {
	BlockNumber *big.Int
	Error       error
	Data        common.BlockData
}

type GetBlocksResult struct {
	BlockNumber *big.Int
	Error       error
	Data        common.Block
}

type GetTransactionsResult struct {
	Error error
	Data  common.Transaction
}

type BlocksPerRequestConfig struct {
	Blocks             int
	Logs               int
	Traces             int
	Receipts           int
	ConcurrentRequests int
}

type IRPCClient interface {
	GetFullBlocks(ctx context.Context, blockNumbers []*big.Int) []GetFullBlockResult
	GetBlocks(ctx context.Context, blockNumbers []*big.Int) []GetBlocksResult
	GetTransactions(ctx context.Context, txHashes []string) []GetTransactionsResult
	GetLatestBlockNumber(ctx context.Context) (*big.Int, error)
	GetChainID() *big.Int
	GetURL() string
	GetBlocksPerRequest() BlocksPerRequestConfig
	IsWebsocket() bool
	SupportsTraceBlock() bool
	SupportsBlockReceipts() bool
	HasCode(ctx context.Context, address string) (bool, error)
	Close()
}

type Client struct {
	mmnService       *MMNGrpcService
	chainID          *big.Int
	blocksPerRequest BlocksPerRequestConfig
}

func Initialize() (IRPCClient, error) {
	mmnService, err := NewMMNGrpcService(config.Cfg.RPC.MMNGRPCURL, config.Cfg.RPC.MMNGRPCUseTLS)
	if err != nil {
		log.Warn().Err(err).Msg("Failed to initialize MMNGrpcService, continuing without it")
	}

	rpc := &Client{
		mmnService:       mmnService,
		blocksPerRequest: GetBlockPerRequestConfig(),
	}

	rpc.chainID = big.NewInt(1337)
	return IRPCClient(rpc), nil
}

func (rpc *Client) GetFullBlocks(ctx context.Context, blockNumbers []*big.Int) []GetFullBlockResult {
	if len(blockNumbers) == 0 {
		return []GetFullBlockResult{}
	}

	if rpc.mmnService == nil {
		err := fmt.Errorf("MMNGrpcService not available")
		return makeFullBlockErrorResults(blockNumbers, err)
	}

	nums := make([]uint64, len(blockNumbers))
	for i, n := range blockNumbers {
		nums[i] = n.Uint64()
	}

	res, err := rpc.mmnService.GetBlockByNumber(ctx, nums)
	if err != nil {
		log.Error().
			Int("requested_blocks", len(blockNumbers)).
			Interface("requested_block_numbers", blockNumbers).
			Err(err).
			Msg("GetFullBlocks: MMN service error - failed to get blocks")
		return makeFullBlockErrorResults(blockNumbers, fmt.Errorf("failed to get full block: %w", err))
	}

	log.Info().
		Int("requested_blocks", len(blockNumbers)).
		Int("response_blocks_count", len(res.Blocks)).
		Msg("GetFullBlocks: MMN service response received")

	if len(blockNumbers) > 0 {
		log.Debug().
			Str("first_requested_block", blockNumbers[0].String()).
			Str("last_requested_block", blockNumbers[len(blockNumbers)-1].String()).
			Msg("GetFullBlocks: requested block range")
	}

	// Map returned blocks by their actual Slot (MMN omits finalized empty blocks).
	rawBlocks := convertPBBlocksToBatchResults(res.Blocks)
	if len(rawBlocks) == 0 {
		log.Debug().
			Int("requested_blocks", len(blockNumbers)).
			Msg("GetFullBlocks: all requested finalized slots were empty")
		return []GetFullBlockResult{}
	}

	results := SerializeFullBlocks(rpc.chainID, rawBlocks, nil, nil, nil)

	finalSuccessfulCount := 0
	finalFailedCount := 0
	var failedBlockNumbers []string

	for idx := range results {
		r := &results[idx]
		if r.Error != nil {
			finalFailedCount++
			if r.BlockNumber != nil {
				failedBlockNumbers = append(failedBlockNumbers, r.BlockNumber.String())
			}
			log.Warn().
				Int("idx", idx).
				Err(r.Error).
				Msg("GetFullBlocks: result has error")
		} else if r.BlockNumber != nil {
			finalSuccessfulCount++
		}
	}

	log.Info().
		Int("requested_blocks", len(blockNumbers)).
		Int("results_count", len(results)).
		Int("successful", finalSuccessfulCount).
		Int("failed", finalFailedCount).
		Interface("failed_block_numbers", func() interface{} {
			if len(failedBlockNumbers) > 10 {
				return append(failedBlockNumbers[:10], fmt.Sprintf("... and %d more", len(failedBlockNumbers)-10))
			}
			return failedBlockNumbers
		}()).
		Msg("GetFullBlocks: final results summary")

	return results
}

func makeFullBlockErrorResults(blockNumbers []*big.Int, err error) []GetFullBlockResult {
	results := make([]GetFullBlockResult, len(blockNumbers))
	for i, bn := range blockNumbers {
		results[i] = GetFullBlockResult{
			BlockNumber: bn,
			Error:       err,
		}
	}
	return results
}

func convertPBBlocksToBatchResults(blocks []*pb.Block) []RPCFetchBatchResult[*big.Int, common.RawBlock] {
	rawBlocks := make([]RPCFetchBatchResult[*big.Int, common.RawBlock], 0, len(blocks))
	for _, blk := range blocks {
		if blk == nil {
			continue
		}
		slotBig := new(big.Int).SetUint64(blk.Slot)
		rawBlocks = append(rawBlocks, RPCFetchBatchResult[*big.Int, common.RawBlock]{
			Key:    slotBig,
			Result: convertPBBlockToRawBlock(blk),
			Error:  nil,
		})
	}
	return rawBlocks
}

func (rpc *Client) GetLatestBlockNumber(ctx context.Context) (*big.Int, error) {
	if rpc.mmnService == nil {
		return nil, fmt.Errorf("MMNGrpcService not available")
	}

	res, err := rpc.mmnService.GetBlockNumber(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get latest block number: %v", err)
	}

	log.Debug().Uint64("blockNumber", res.BlockNumber).Msg("Got latest block number from MMN")
	return new(big.Int).SetUint64(res.BlockNumber), nil
}

func (rpc *Client) GetChainID() *big.Int {
	return rpc.chainID
}

func (rpc *Client) GetURL() string {
	return ""
}

func (rpc *Client) GetBlocksPerRequest() BlocksPerRequestConfig {
	return rpc.blocksPerRequest
}

func (rpc *Client) IsWebsocket() bool {
	return false
}

func (rpc *Client) SupportsTraceBlock() bool {
	return false
}

func (rpc *Client) SupportsBlockReceipts() bool {
	return false
}

func (rpc *Client) Close() {
	if rpc.mmnService != nil {
		err := rpc.mmnService.Close()
		if err != nil {
			log.Error().Err(err).Msg("Failed to close MMN gRPC service")
		}
	}
}

func (rpc *Client) HasCode(ctx context.Context, address string) (bool, error) {
	return false, nil
}

func (rpc *Client) GetBlocks(ctx context.Context, blockNumbers []*big.Int) []GetBlocksResult {
	fullBlocks := rpc.GetFullBlocks(ctx, blockNumbers)

	results := make([]GetBlocksResult, len(fullBlocks))
	for i := range fullBlocks {
		fullBlock := &fullBlocks[i]
		results[i] = GetBlocksResult{
			BlockNumber: fullBlock.BlockNumber,
			Error:       fullBlock.Error,
			Data:        fullBlock.Data.Block,
		}
	}

	return results
}

func (rpc *Client) GetTransactions(ctx context.Context, txHashes []string) []GetTransactionsResult {
	results := make([]GetTransactionsResult, len(txHashes))
	for i := range txHashes {
		results[i] = GetTransactionsResult{
			Error: fmt.Errorf("GetTransactions not supported for MMN gRPC"),
			Data:  common.Transaction{},
		}
	}
	return results
}

// convertPBBlockToRawBlock converts a protobuf Block to common.RawBlock format
func convertPBBlockToRawBlock(pbBlock *pb.Block) common.RawBlock {
	rawBlock := make(common.RawBlock)

	// Convert slot to block number
	rawBlock["number"] = fmt.Sprintf("%x", pbBlock.Slot)

	// Convert hash
	rawBlock["hash"] = fmt.Sprintf("%x", pbBlock.Hash)
	rawBlock["parentHash"] = fmt.Sprintf("%x", pbBlock.PrevHash)

	// Convert timestamp
	rawBlock["timestamp"] = fmt.Sprintf("%x", pbBlock.Timestamp)

	// Convert miner/author
	rawBlock["miner"] = pbBlock.LeaderId

	// Convert transactions from TransactionData
	var transactions []interface{}
	if pbBlock.TransactionData != nil {
		for i, txData := range pbBlock.TransactionData {
			rawTx := convertPBTransactionDataToRawTransaction(
				txData,
				fmt.Sprintf("%x", pbBlock.Hash),
				pbBlock.Slot,
				uint64(i),
			)
			transactions = append(transactions, rawTx)
		}
	}
	rawBlock["transactions"] = transactions

	// Set default values for Ethereum-compatible fields
	rawBlock["nonce"] = "0x0"
	rawBlock["sha3Uncles"] = "0x0000000000000000000000000000000000000000000000000000000000000000"
	rawBlock["mixHash"] = "0x0000000000000000000000000000000000000000000000000000000000000000"
	rawBlock["stateRoot"] = "0x0000000000000000000000000000000000000000000000000000000000000000"
	rawBlock["transactionsRoot"] = "0x0000000000000000000000000000000000000000000000000000000000000000"
	rawBlock["receiptsRoot"] = "0x0000000000000000000000000000000000000000000000000000000000000000"
	rawBlock["logsBloom"] = "0x00000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000"
	rawBlock["difficulty"] = "0x0"
	rawBlock["totalDifficulty"] = "0x0"
	rawBlock["size"] = "0x0"
	rawBlock["extraData"] = "0x" //nolint:goconst // protocol literal
	rawBlock["gasLimit"] = "0x0"
	rawBlock["gasUsed"] = "0x0"
	rawBlock["baseFeePerGas"] = "0x0"
	rawBlock["withdrawalsRoot"] = "0x0000000000000000000000000000000000000000000000000000000000000000"

	return rawBlock
}

// convertPBTransactionDataToRawTransaction converts a protobuf TransactionData to common.RawTransaction format
func convertPBTransactionDataToRawTransaction(pbTransactionData *pb.TransactionData, blockHash string, blockNumber, txIndex uint64) map[string]interface{} {
	rawTransaction := make(map[string]interface{})
	// Convert transaction hash
	rawTransaction["hash"] = pbTransactionData.TxHash

	// Convert addresses
	rawTransaction["from"] = pbTransactionData.Sender
	rawTransaction["to"] = pbTransactionData.Recipient

	// Convert amount to hex format
	rawTransaction["value"] = pbTransactionData.Amount

	// Convert nonce to hex format
	rawTransaction["nonce"] = fmt.Sprintf("%x", pbTransactionData.Nonce)

	rawTransaction["transactionTimestamp"] = fmt.Sprintf("%x", pbTransactionData.Timestamp)

	rawTransaction["textData"] = pbTransactionData.TextData

	rawTransaction["extra_info"] = pbTransactionData.ExtraInfo

	rawTransaction["transaction_type"] = fmt.Sprintf("%x", pbTransactionData.TransactionType)
	// Block information
	rawTransaction["blockHash"] = blockHash
	rawTransaction["blockNumber"] = fmt.Sprintf("%x", blockNumber)
	rawTransaction["transactionIndex"] = txIndex
	status := uint64(pbTransactionData.Status)
	rawTransaction["status"] = &status

	// Set default values for Ethereum-compatible fields
	rawTransaction["gas"] = "0x0"
	rawTransaction["gasPrice"] = "0x0"
	rawTransaction["input"] = "0x"
	rawTransaction["type"] = "0x0"
	rawTransaction["r"] = "0x0"
	rawTransaction["s"] = "0x0"
	rawTransaction["v"] = "0x0"
	rawTransaction["maxFeePerGas"] = "0x0"
	rawTransaction["maxPriorityFeePerGas"] = "0x0"
	rawTransaction["maxFeePerBlobGas"] = "0x0"
	rawTransaction["blobVersionedHashes"] = []string{}
	rawTransaction["accessList"] = nil
	rawTransaction["authorizationList"] = nil

	return rawTransaction
}
