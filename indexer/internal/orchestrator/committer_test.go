package orchestrator

import (
	"context"
	"fmt"
	"math/big"
	"testing"
	"time"

	config "github.com/mezonai/mmn-tx-explorer/indexer/configs"
	"github.com/mezonai/mmn-tx-explorer/indexer/internal/common"
	"github.com/mezonai/mmn-tx-explorer/indexer/internal/rpc"
	"github.com/mezonai/mmn-tx-explorer/indexer/internal/storage"
	mocks "github.com/mezonai/mmn-tx-explorer/indexer/test/mocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

// Publisher interface for testing
type PublisherInterface interface {
	PublishBlockData(data []common.BlockData) error
	Close() error
}

// Helper function to create storage with proper interface
func createMockStorage(t *testing.T) (storage.IStorage, *mocks.MockIMainStorage, *mocks.MockIStagingStorage) {
	mockMainStorage := mocks.NewMockIMainStorage(t)
	mockStagingStorage := mocks.NewMockIStagingStorage(t)

	mockStorage := storage.IStorage{
		MainStorage:    interface{}(mockMainStorage).(storage.IMainStorage),
		StagingStorage: mockStagingStorage,
	}

	return mockStorage, mockMainStorage, mockStagingStorage
}

func TestNewCommitter(t *testing.T) {
	mockRPC := mocks.NewMockIRPCClient(t)
	mockStorage, _, _ := createMockStorage(t)

	committer := NewCommitter(mockRPC, mockStorage)
	committer.workMode = WorkModeBackfill

	assert.NotNil(t, committer)
	assert.Equal(t, DefaultCommitterTriggerInterval, committer.triggerIntervalMs)
	assert.Equal(t, DefaultBlocksPerCommit, committer.blocksPerCommit)
}

func TestGetBlockNumbersToCommit(t *testing.T) {
	mockRPC := mocks.NewMockIRPCClient(t)
	mockStorage, mockMainStorage, _ := createMockStorage(t)

	committer := NewCommitter(mockRPC, mockStorage)
	committer.workMode = WorkModeBackfill
	chainID := big.NewInt(1)

	mockRPC.EXPECT().GetChainID().Return(chainID)
	mockMainStorage.EXPECT().GetMaxBlockNumber(chainID).Return(big.NewInt(100), nil)

	blockNumbers, err := committer.getBlockNumbersToCommit(context.Background())

	assert.NoError(t, err)
	assert.Equal(t, committer.blocksPerCommit, len(blockNumbers))
	assert.Equal(t, big.NewInt(101), blockNumbers[0])
	assert.Equal(t, big.NewInt(100+int64(committer.blocksPerCommit)), blockNumbers[len(blockNumbers)-1])
}

func TestGetBlockNumbersToCommitWithoutConfiguredAndNotStored(t *testing.T) {
	// start from 0
	mockRPC := mocks.NewMockIRPCClient(t)
	mockStorage, mockMainStorage, _ := createMockStorage(t)

	committer := NewCommitter(mockRPC, mockStorage)
	committer.workMode = WorkModeBackfill
	chainID := big.NewInt(1)

	mockRPC.EXPECT().GetChainID().Return(chainID)
	mockMainStorage.EXPECT().GetMaxBlockNumber(chainID).Return(big.NewInt(0), nil)

	blockNumbers, err := committer.getBlockNumbersToCommit(context.Background())

	assert.NoError(t, err)
	assert.Equal(t, committer.blocksPerCommit, len(blockNumbers))
	assert.Equal(t, big.NewInt(0), blockNumbers[0])
	assert.Equal(t, big.NewInt(int64(committer.blocksPerCommit)-1), blockNumbers[len(blockNumbers)-1])
}

func TestGetBlockNumbersToCommitWithConfiguredAndNotStored(t *testing.T) {
	// start from configured
	defer func() { config.Cfg = config.Config{} }()
	config.Cfg.Committer.FromBlock = 50

	mockRPC := mocks.NewMockIRPCClient(t)
	mockStorage, mockMainStorage, _ := createMockStorage(t)

	committer := NewCommitter(mockRPC, mockStorage)
	committer.workMode = WorkModeBackfill
	chainID := big.NewInt(1)

	mockRPC.EXPECT().GetChainID().Return(chainID)
	mockMainStorage.EXPECT().GetMaxBlockNumber(chainID).Return(big.NewInt(0), nil)

	blockNumbers, err := committer.getBlockNumbersToCommit(context.Background())

	assert.NoError(t, err)
	assert.Equal(t, committer.blocksPerCommit, len(blockNumbers))
	assert.Equal(t, big.NewInt(50), blockNumbers[0])
	assert.Equal(t, big.NewInt(50+int64(committer.blocksPerCommit)-1), blockNumbers[len(blockNumbers)-1])
}

func TestGetBlockNumbersToCommitWithConfiguredAndStored(t *testing.T) {
	// start from stored + 1
	defer func() { config.Cfg = config.Config{} }()
	config.Cfg.Committer.FromBlock = 50

	mockRPC := mocks.NewMockIRPCClient(t)
	mockStorage, mockMainStorage, _ := createMockStorage(t)

	committer := NewCommitter(mockRPC, mockStorage)
	committer.workMode = WorkModeBackfill
	chainID := big.NewInt(1)

	mockRPC.EXPECT().GetChainID().Return(chainID)
	mockMainStorage.EXPECT().GetMaxBlockNumber(chainID).Return(big.NewInt(2000), nil)

	blockNumbers, err := committer.getBlockNumbersToCommit(context.Background())

	assert.NoError(t, err)
	assert.Equal(t, committer.blocksPerCommit, len(blockNumbers))
	assert.Equal(t, big.NewInt(2001), blockNumbers[0])
	assert.Equal(t, big.NewInt(2000+int64(committer.blocksPerCommit)), blockNumbers[len(blockNumbers)-1])
}

func TestGetBlockNumbersToCommitWithoutConfiguredAndStored(t *testing.T) {
	// start from stored + 1
	mockRPC := mocks.NewMockIRPCClient(t)
	mockStorage, mockMainStorage, _ := createMockStorage(t)

	committer := NewCommitter(mockRPC, mockStorage)
	committer.workMode = WorkModeBackfill
	chainID := big.NewInt(1)

	mockRPC.EXPECT().GetChainID().Return(chainID)
	mockMainStorage.EXPECT().GetMaxBlockNumber(chainID).Return(big.NewInt(2000), nil)

	blockNumbers, err := committer.getBlockNumbersToCommit(context.Background())

	assert.NoError(t, err)
	assert.Equal(t, committer.blocksPerCommit, len(blockNumbers))
	assert.Equal(t, big.NewInt(2001), blockNumbers[0])
	assert.Equal(t, big.NewInt(2000+int64(committer.blocksPerCommit)), blockNumbers[len(blockNumbers)-1])
}

func TestGetBlockNumbersToCommitWithStoredHigherThanInMemory(t *testing.T) {
	// start from stored + 1
	defer func() { config.Cfg = config.Config{} }()
	config.Cfg.Committer.FromBlock = 100

	mockRPC := mocks.NewMockIRPCClient(t)
	mockStorage, mockMainStorage, _ := createMockStorage(t)

	committer := NewCommitter(mockRPC, mockStorage)
	committer.workMode = WorkModeBackfill
	chainID := big.NewInt(1)

	mockRPC.EXPECT().GetChainID().Return(chainID)
	mockMainStorage.EXPECT().GetMaxBlockNumber(chainID).Return(big.NewInt(2000), nil)

	blockNumbers, err := committer.getBlockNumbersToCommit(context.Background())

	assert.NoError(t, err)
	assert.Equal(t, committer.blocksPerCommit, len(blockNumbers))
	assert.Equal(t, big.NewInt(2001), blockNumbers[0])
	assert.Equal(t, big.NewInt(2000+int64(committer.blocksPerCommit)), blockNumbers[len(blockNumbers)-1])
}

func TestGetBlockNumbersToCommitWithStoredLowerThanInMemory(t *testing.T) {
	// return empty array
	defer func() { config.Cfg = config.Config{} }()
	config.Cfg.Committer.FromBlock = 100

	mockRPC := mocks.NewMockIRPCClient(t)
	mockStorage, mockMainStorage, _ := createMockStorage(t)

	committer := NewCommitter(mockRPC, mockStorage)
	committer.workMode = WorkModeBackfill
	chainID := big.NewInt(1)

	mockRPC.EXPECT().GetChainID().Return(chainID)
	mockMainStorage.EXPECT().GetMaxBlockNumber(chainID).Return(big.NewInt(99), nil)

	blockNumbers, err := committer.getBlockNumbersToCommit(context.Background())

	assert.NoError(t, err)
	assert.Equal(t, 0, len(blockNumbers))
}

func TestGetBlockNumbersToCommitWithStoredEqualThanInMemory(t *testing.T) {
	// start from stored + 1
	defer func() { config.Cfg = config.Config{} }()
	config.Cfg.Committer.FromBlock = 2000

	mockRPC := mocks.NewMockIRPCClient(t)
	mockStorage, mockMainStorage, _ := createMockStorage(t)

	committer := NewCommitter(mockRPC, mockStorage)
	committer.workMode = WorkModeBackfill
	chainID := big.NewInt(1)

	mockRPC.EXPECT().GetChainID().Return(chainID)
	mockMainStorage.EXPECT().GetMaxBlockNumber(chainID).Return(big.NewInt(2000), nil)

	blockNumbers, err := committer.getBlockNumbersToCommit(context.Background())

	assert.NoError(t, err)
	assert.Equal(t, committer.blocksPerCommit, len(blockNumbers))
	assert.Equal(t, big.NewInt(2001), blockNumbers[0])
	assert.Equal(t, big.NewInt(2000+int64(committer.blocksPerCommit)), blockNumbers[len(blockNumbers)-1])
}

func TestGetSequentialBlockDataToCommit(t *testing.T) {
	defer func() { config.Cfg = config.Config{} }()
	config.Cfg.Committer.BlocksPerCommit = 3

	mockRPC := mocks.NewMockIRPCClient(t)
	mockStorage, mockMainStorage, mockStagingStorage := createMockStorage(t)

	committer := NewCommitter(mockRPC, mockStorage)
	committer.workMode = WorkModeBackfill
	chainID := big.NewInt(1)

	mockRPC.EXPECT().GetChainID().Return(chainID)
	mockMainStorage.EXPECT().GetMaxBlockNumber(chainID).Return(big.NewInt(100), nil)

	blockData := []common.BlockData{
		{Block: common.Block{Number: big.NewInt(101)}},
		{Block: common.Block{Number: big.NewInt(102)}},
		{Block: common.Block{Number: big.NewInt(103)}},
	}
	mockStagingStorage.EXPECT().GetStagingData(&storage.QueryFilter{
		ChainID:      chainID,
		BlockNumbers: []*big.Int{big.NewInt(101), big.NewInt(102), big.NewInt(103)},
	}).Return(blockData, nil)

	result, err := committer.getSequentialBlockDataToCommit(context.Background())

	assert.NoError(t, err)
	assert.NotNil(t, result)
	assert.Equal(t, 3, len(result))
}

func TestGetSequentialBlockDataToCommitWithDuplicateBlocks(t *testing.T) {
	defer func() { config.Cfg = config.Config{} }()
	config.Cfg.Committer.BlocksPerCommit = 3

	mockRPC := mocks.NewMockIRPCClient(t)
	mockStorage, mockMainStorage, mockStagingStorage := createMockStorage(t)

	committer := NewCommitter(mockRPC, mockStorage)
	committer.workMode = WorkModeBackfill
	chainID := big.NewInt(1)

	mockRPC.EXPECT().GetChainID().Return(chainID)
	mockMainStorage.EXPECT().GetMaxBlockNumber(chainID).Return(big.NewInt(100), nil)

	blockData := []common.BlockData{
		{Block: common.Block{Number: big.NewInt(101)}},
		{Block: common.Block{Number: big.NewInt(102)}},
		{Block: common.Block{Number: big.NewInt(102)}},
		{Block: common.Block{Number: big.NewInt(103)}},
		{Block: common.Block{Number: big.NewInt(103)}},
	}
	mockStagingStorage.EXPECT().GetStagingData(&storage.QueryFilter{
		ChainID:      chainID,
		BlockNumbers: []*big.Int{big.NewInt(101), big.NewInt(102), big.NewInt(103)},
	}).Return(blockData, nil)

	result, err := committer.getSequentialBlockDataToCommit(context.Background())

	assert.NoError(t, err)
	assert.NotNil(t, result)
	assert.Equal(t, 3, len(result))
	assert.Equal(t, big.NewInt(101), result[0].Block.Number)
	assert.Equal(t, big.NewInt(102), result[1].Block.Number)
	assert.Equal(t, big.NewInt(103), result[2].Block.Number)
}

func TestCommitDeletesAfterPublish(t *testing.T) {
	mockRPC := mocks.NewMockIRPCClient(t)
	mockStorage, mockMainStorage, mockStagingStorage := createMockStorage(t)

	committer := NewCommitter(mockRPC, mockStorage)
	committer.workMode = WorkModeBackfill

	chainID := big.NewInt(1)
	blockData := []common.BlockData{
		{Block: common.Block{ChainID: chainID, Number: big.NewInt(101)}},
		{Block: common.Block{ChainID: chainID, Number: big.NewInt(102)}},
	}

	deleteDone := make(chan struct{})

	committer.lastPublishedBlock.Store(102)

	mockRPC.EXPECT().GetChainID().Return(chainID)
	mockMainStorage.EXPECT().InsertBlockData(blockData).Return(nil)
	mockStagingStorage.EXPECT().DeleteOlderThan(chainID, big.NewInt(102)).RunAndReturn(func(*big.Int, *big.Int) error {
		close(deleteDone)
		return nil
	})

	err := committer.commit(blockData)
	assert.NoError(t, err)

	select {
	case <-deleteDone:
	case <-time.After(2 * time.Second):
		t.Fatal("DeleteOlderThan was not called within timeout period")
	}
}

func TestCommitParallelPublisherMode(t *testing.T) {
	defer func() { config.Cfg = config.Config{} }()
	config.Cfg.Publisher.Mode = ParallelPublisherMode

	mockRPC := mocks.NewMockIRPCClient(t)
	mockStorage, mockMainStorage, mockStagingStorage := createMockStorage(t)

	committer := NewCommitter(mockRPC, mockStorage)
	committer.workMode = WorkModeLive

	chainID := big.NewInt(1)
	blockData := []common.BlockData{
		{Block: common.Block{ChainID: chainID, Number: big.NewInt(101)}},
		{Block: common.Block{ChainID: chainID, Number: big.NewInt(102)}},
	}

	mockMainStorage.EXPECT().InsertBlockData(blockData).Return(nil)

	err := committer.commit(blockData)
	assert.NoError(t, err)

	mockStagingStorage.AssertNotCalled(t, "GetLastPublishedBlockNumber", mock.Anything)
	mockStagingStorage.AssertNotCalled(t, "SetLastPublishedBlockNumber", mock.Anything, mock.Anything)
	mockStagingStorage.AssertNotCalled(t, "DeleteOlderThan", mock.Anything, mock.Anything)
}

func TestCleanupProcessedStagingBlocks(t *testing.T) {
	mockRPC := mocks.NewMockIRPCClient(t)
	mockStorage, _, mockStagingStorage := createMockStorage(t)

	committer := NewCommitter(mockRPC, mockStorage)

	chainID := big.NewInt(1)
	committer.lastCommittedBlock.Store(100)
	committer.lastPublishedBlock.Store(0)

	committer.cleanupProcessedStagingBlocks()
	mockStagingStorage.AssertNotCalled(t, "DeleteOlderThan", mock.Anything, mock.Anything)

	committer.lastPublishedBlock.Store(90)
	mockRPC.EXPECT().GetChainID().Return(chainID)
	mockStagingStorage.EXPECT().DeleteOlderThan(chainID, big.NewInt(90)).Return(nil)
	committer.cleanupProcessedStagingBlocks()
}
func TestHandleGap(t *testing.T) {
	mockRPC := mocks.NewMockIRPCClient(t)
	mockStorage, _, mockStagingStorage := createMockStorage(t)

	committer := NewCommitter(mockRPC, mockStorage)
	committer.workMode = WorkModeBackfill

	expectedStartBlockNumber := big.NewInt(100)
	actualFirstBlock := common.Block{Number: big.NewInt(105)}

	mockRPC.EXPECT().GetBlocksPerRequest().Return(rpc.BlocksPerRequestConfig{
		Blocks: 5,
	})
	mockRPC.EXPECT().GetFullBlocks(context.Background(), []*big.Int{big.NewInt(100), big.NewInt(101), big.NewInt(102), big.NewInt(103), big.NewInt(104)}).Return([]rpc.GetFullBlockResult{
		{BlockNumber: big.NewInt(100), Data: common.BlockData{Block: common.Block{Number: big.NewInt(100)}}},
		{BlockNumber: big.NewInt(101), Data: common.BlockData{Block: common.Block{Number: big.NewInt(101)}}},
		{BlockNumber: big.NewInt(102), Data: common.BlockData{Block: common.Block{Number: big.NewInt(102)}}},
		{BlockNumber: big.NewInt(103), Data: common.BlockData{Block: common.Block{Number: big.NewInt(103)}}},
		{BlockNumber: big.NewInt(104), Data: common.BlockData{Block: common.Block{Number: big.NewInt(104)}}},
	})
	mockStagingStorage.EXPECT().InsertStagingData(mock.Anything).Return(nil)

	err := committer.handleGap(context.Background(), expectedStartBlockNumber, &actualFirstBlock)

	assert.Error(t, err)
	assert.Contains(t, err.Error(), "first block number (105) in commit batch does not match expected (100)")
}

func TestNewCommitterWithOptions(t *testing.T) {
	mockRPC := mocks.NewMockIRPCClient(t)
	mockStorage, _, _ := createMockStorage(t)

	workModeChan := make(chan WorkMode, 1)
	validator := &Validator{}

	committer := NewCommitter(mockRPC, mockStorage,
		WithCommitterWorkModeChan(workModeChan),
		WithValidator(validator),
	)

	assert.NotNil(t, committer)
	assert.Equal(t, workModeChan, committer.workModeChan)
	assert.Equal(t, validator, committer.validator)
	assert.Equal(t, DefaultCommitterTriggerInterval, committer.triggerIntervalMs)
	assert.Equal(t, DefaultBlocksPerCommit, committer.blocksPerCommit)
}

func TestGetBlockNumbersToPublish(t *testing.T) {
	mockRPC := mocks.NewMockIRPCClient(t)
	mockStorage, _, mockStagingStorage := createMockStorage(t)

	committer := NewCommitter(mockRPC, mockStorage)
	committer.workMode = WorkModeBackfill
	chainID := big.NewInt(1)

	mockRPC.EXPECT().GetChainID().Return(chainID)
	mockStagingStorage.EXPECT().GetLastPublishedBlockNumber(chainID).Return(big.NewInt(100), nil)

	blockNumbers, err := committer.getBlockNumbersToPublish(context.Background())

	assert.NoError(t, err)
	assert.Equal(t, committer.blocksPerCommit, len(blockNumbers))
	assert.Equal(t, big.NewInt(101), blockNumbers[0])
	assert.Equal(t, big.NewInt(100+int64(committer.blocksPerCommit)), blockNumbers[len(blockNumbers)-1])
}

func TestGetBlockNumbersToPublishWithoutConfiguredAndNotStored(t *testing.T) {
	mockRPC := mocks.NewMockIRPCClient(t)
	mockStorage, _, mockStagingStorage := createMockStorage(t)

	committer := NewCommitter(mockRPC, mockStorage)
	committer.workMode = WorkModeBackfill
	chainID := big.NewInt(1)

	mockRPC.EXPECT().GetChainID().Return(chainID)
	mockStagingStorage.EXPECT().GetLastPublishedBlockNumber(chainID).Return(big.NewInt(0), nil)

	blockNumbers, err := committer.getBlockNumbersToPublish(context.Background())

	assert.NoError(t, err)
	assert.Equal(t, committer.blocksPerCommit, len(blockNumbers))
	assert.Equal(t, big.NewInt(0), blockNumbers[0])
	assert.Equal(t, big.NewInt(int64(committer.blocksPerCommit)-1), blockNumbers[len(blockNumbers)-1])
}

func TestGetBlockNumbersToPublishWithStoredLowerThanInMemory(t *testing.T) {
	defer func() { config.Cfg = config.Config{} }()
	config.Cfg.Committer.FromBlock = 100

	mockRPC := mocks.NewMockIRPCClient(t)
	mockStorage, _, mockStagingStorage := createMockStorage(t)

	committer := NewCommitter(mockRPC, mockStorage)
	committer.workMode = WorkModeBackfill
	chainID := big.NewInt(1)

	mockRPC.EXPECT().GetChainID().Return(chainID)
	mockStagingStorage.EXPECT().GetLastPublishedBlockNumber(chainID).Return(big.NewInt(99), nil)

	blockNumbers, err := committer.getBlockNumbersToPublish(context.Background())

	assert.NoError(t, err)
	assert.Equal(t, 0, len(blockNumbers))
}

func TestGetBlockToCommitUntilBackfillMode(t *testing.T) {
	mockRPC := mocks.NewMockIRPCClient(t)
	mockStorage, _, _ := createMockStorage(t)

	committer := NewCommitter(mockRPC, mockStorage)
	committer.workMode = WorkModeBackfill
	committer.blocksPerCommit = 100

	latestCommittedBlockNumber := big.NewInt(1000)
	endBlock, err := committer.getBlockToCommitUntil(context.Background(), latestCommittedBlockNumber)

	assert.NoError(t, err)
	assert.Equal(t, big.NewInt(1100), endBlock)
}

func TestGetBlockToCommitUntilLiveMode(t *testing.T) {
	mockRPC := mocks.NewMockIRPCClient(t)
	mockStorage, _, _ := createMockStorage(t)

	committer := NewCommitter(mockRPC, mockStorage)
	committer.workMode = WorkModeLive
	committer.blocksPerCommit = 100

	latestCommittedBlockNumber := big.NewInt(1000)
	mockRPC.EXPECT().GetLatestBlockNumber(context.Background()).Return(big.NewInt(1050), nil)

	endBlock, err := committer.getBlockToCommitUntil(context.Background(), latestCommittedBlockNumber)

	assert.NoError(t, err)
	assert.Equal(t, big.NewInt(1050), endBlock)
}

func TestGetBlockToCommitUntilLiveModeWithHigherRPCBlock(t *testing.T) {
	mockRPC := mocks.NewMockIRPCClient(t)
	mockStorage, _, _ := createMockStorage(t)

	committer := NewCommitter(mockRPC, mockStorage)
	committer.workMode = WorkModeLive
	committer.blocksPerCommit = 100

	latestCommittedBlockNumber := big.NewInt(1000)
	mockRPC.EXPECT().GetLatestBlockNumber(context.Background()).Return(big.NewInt(1200), nil)

	endBlock, err := committer.getBlockToCommitUntil(context.Background(), latestCommittedBlockNumber)

	assert.NoError(t, err)
	assert.Equal(t, big.NewInt(1100), endBlock)
}

func TestFetchBlockDataBackfillMode(t *testing.T) {
	mockRPC := mocks.NewMockIRPCClient(t)
	mockStorage, _, mockStagingStorage := createMockStorage(t)

	committer := NewCommitter(mockRPC, mockStorage)
	committer.workMode = WorkModeBackfill
	chainID := big.NewInt(1)

	blockNumbers := []*big.Int{big.NewInt(101), big.NewInt(102)}
	expectedBlockData := []common.BlockData{
		{Block: common.Block{Number: big.NewInt(101)}},
		{Block: common.Block{Number: big.NewInt(102)}},
	}

	mockRPC.EXPECT().GetChainID().Return(chainID)
	mockStagingStorage.EXPECT().GetStagingData(&storage.QueryFilter{
		ChainID:      chainID,
		BlockNumbers: blockNumbers,
	}).Return(expectedBlockData, nil)

	result, err := committer.fetchBlockData(context.Background(), blockNumbers)

	assert.NoError(t, err)
	assert.Equal(t, expectedBlockData, result)
}

func TestFetchBlockDataBackfillModeEmptyResult(t *testing.T) {
	mockRPC := mocks.NewMockIRPCClient(t)
	mockStorage, _, mockStagingStorage := createMockStorage(t)

	committer := NewCommitter(mockRPC, mockStorage)
	committer.workMode = WorkModeBackfill
	chainID := big.NewInt(1)

	blockNumbers := []*big.Int{big.NewInt(101), big.NewInt(102)}

	mockRPC.EXPECT().GetChainID().Return(chainID).Times(2) // Called once in fetchBlockData, once in handleMissingStagingData
	mockStagingStorage.EXPECT().GetStagingData(&storage.QueryFilter{
		ChainID:      chainID,
		BlockNumbers: blockNumbers,
	}).Return([]common.BlockData{}, nil)
	mockStagingStorage.EXPECT().GetLastStagedBlockNumber(chainID, big.NewInt(102), big.NewInt(0)).Return(nil, nil)

	result, err := committer.fetchBlockData(context.Background(), blockNumbers)

	assert.NoError(t, err)
	assert.Nil(t, result)
}

func TestGetSequentialBlockDataWithGap(t *testing.T) {
	mockRPC := mocks.NewMockIRPCClient(t)
	mockStorage, _, mockStagingStorage := createMockStorage(t)

	committer := NewCommitter(mockRPC, mockStorage)
	committer.workMode = WorkModeBackfill
	chainID := big.NewInt(1)

	blockNumbers := []*big.Int{big.NewInt(101), big.NewInt(102), big.NewInt(103)}
	blockData := []common.BlockData{
		{Block: common.Block{Number: big.NewInt(103)}}, // Out-of-order + sparse gap at 102
		{Block: common.Block{Number: big.NewInt(101)}},
	}

	mockRPC.EXPECT().GetChainID().Return(chainID)
	mockStagingStorage.EXPECT().GetStagingData(&storage.QueryFilter{
		ChainID:      chainID,
		BlockNumbers: blockNumbers,
	}).Return(blockData, nil)

	result, err := committer.getSequentialBlockData(context.Background(), blockNumbers)

	assert.NoError(t, err)
	assert.Equal(t, 2, len(result))
	assert.Equal(t, big.NewInt(101), result[0].Block.Number)
	assert.Equal(t, big.NewInt(103), result[1].Block.Number)
}

func TestGetSequentialBlockDataToPublish(t *testing.T) {
	defer func() { config.Cfg = config.Config{} }()
	config.Cfg.Committer.BlocksPerCommit = 3

	mockRPC := mocks.NewMockIRPCClient(t)
	mockStorage, _, mockStagingStorage := createMockStorage(t)

	committer := NewCommitter(mockRPC, mockStorage)
	committer.workMode = WorkModeBackfill
	chainID := big.NewInt(1)

	mockRPC.EXPECT().GetChainID().Return(chainID)
	mockStagingStorage.EXPECT().GetLastPublishedBlockNumber(chainID).Return(big.NewInt(100), nil)

	blockData := []common.BlockData{
		{Block: common.Block{Number: big.NewInt(101)}},
		{Block: common.Block{Number: big.NewInt(102)}},
		{Block: common.Block{Number: big.NewInt(103)}},
	}
	mockStagingStorage.EXPECT().GetStagingData(&storage.QueryFilter{
		ChainID:      chainID,
		BlockNumbers: []*big.Int{big.NewInt(101), big.NewInt(102), big.NewInt(103)},
	}).Return(blockData, nil)

	result, err := committer.getSequentialBlockDataToPublish(context.Background())

	assert.NoError(t, err)
	assert.NotNil(t, result)
	assert.Equal(t, 3, len(result))
}

func TestPublish(t *testing.T) {
	mockRPC := mocks.NewMockIRPCClient(t)
	mockStorage, _, mockStagingStorage := createMockStorage(t)

	committer := NewCommitter(mockRPC, mockStorage)
	committer.workMode = WorkModeBackfill
	committer.blocksPerCommit = 2 // Set small value for testing
	chainID := big.NewInt(1)

	mockRPC.EXPECT().GetChainID().Return(chainID).Times(3) // Called in getBlockNumbersToPublish, fetchBlockData, and publish
	mockStagingStorage.EXPECT().GetLastPublishedBlockNumber(chainID).Return(big.NewInt(100), nil)

	blockData := []common.BlockData{
		{Block: common.Block{Number: big.NewInt(101)}},
		{Block: common.Block{Number: big.NewInt(102)}},
	}
	mockStagingStorage.EXPECT().GetStagingData(&storage.QueryFilter{
		ChainID:      chainID,
		BlockNumbers: []*big.Int{big.NewInt(101), big.NewInt(102)},
	}).Return(blockData, nil)

	// Since publisher is disabled by default in tests, it won't actually call PublishBlockData
	// The test should verify that publish succeeds when publisher is disabled
	mockStagingStorage.EXPECT().SetLastPublishedBlockNumber(chainID, big.NewInt(102)).Return(nil)

	err := committer.publish(context.Background())

	assert.NoError(t, err)
}

func TestPublishEmptyData(t *testing.T) {
	mockRPC := mocks.NewMockIRPCClient(t)
	mockStorage, _, mockStagingStorage := createMockStorage(t)

	committer := NewCommitter(mockRPC, mockStorage)
	committer.workMode = WorkModeBackfill
	committer.blocksPerCommit = 2 // Set small value for testing
	chainID := big.NewInt(1)

	mockRPC.EXPECT().GetChainID().Return(chainID).Times(3) // Called in getBlockNumbersToPublish, fetchBlockData, and handleMissingStagingData
	mockStagingStorage.EXPECT().GetLastPublishedBlockNumber(chainID).Return(big.NewInt(100), nil)

	mockStagingStorage.EXPECT().GetStagingData(&storage.QueryFilter{
		ChainID:      chainID,
		BlockNumbers: []*big.Int{big.NewInt(101), big.NewInt(102)},
	}).Return([]common.BlockData{}, nil)
	mockStagingStorage.EXPECT().GetLastStagedBlockNumber(chainID, big.NewInt(102), big.NewInt(0)).Return(nil, nil)

	err := committer.publish(context.Background())

	assert.NoError(t, err)
}

func TestHandleMissingStagingData(t *testing.T) {
	defer func() { config.Cfg = config.Config{} }()
	config.Cfg.Committer.BlocksPerCommit = 5

	mockRPC := mocks.NewMockIRPCClient(t)
	mockStorage, mockMainStorage, mockStagingStorage := createMockStorage(t)

	committer := NewCommitter(mockRPC, mockStorage)
	committer.workMode = WorkModeBackfill

	chainID := big.NewInt(1)
	mockRPC.EXPECT().GetChainID().Return(chainID)
	mockRPC.EXPECT().GetBlocksPerRequest().Return(rpc.BlocksPerRequestConfig{
		Blocks: 100,
	})
	mockRPC.EXPECT().GetFullBlocks(context.Background(), []*big.Int{big.NewInt(0), big.NewInt(1), big.NewInt(2), big.NewInt(3), big.NewInt(4)}).Return([]rpc.GetFullBlockResult{
		{BlockNumber: big.NewInt(0), Data: common.BlockData{Block: common.Block{Number: big.NewInt(0)}}},
		{BlockNumber: big.NewInt(1), Data: common.BlockData{Block: common.Block{Number: big.NewInt(1)}}},
		{BlockNumber: big.NewInt(2), Data: common.BlockData{Block: common.Block{Number: big.NewInt(2)}}},
		{BlockNumber: big.NewInt(3), Data: common.BlockData{Block: common.Block{Number: big.NewInt(3)}}},
		{BlockNumber: big.NewInt(4), Data: common.BlockData{Block: common.Block{Number: big.NewInt(4)}}},
	})
	mockStagingStorage.EXPECT().InsertStagingData(mock.Anything).Return(nil)

	mockMainStorage.EXPECT().GetMaxBlockNumber(chainID).Return(big.NewInt(0), nil)
	expectedEndBlock := big.NewInt(4)
	mockStagingStorage.EXPECT().GetLastStagedBlockNumber(chainID, expectedEndBlock, big.NewInt(0)).Return(big.NewInt(20), nil)

	blockData := []common.BlockData{}
	mockStagingStorage.EXPECT().GetStagingData(&storage.QueryFilter{
		ChainID:      chainID,
		BlockNumbers: []*big.Int{big.NewInt(0), big.NewInt(1), big.NewInt(2), big.NewInt(3), big.NewInt(4)},
	}).Return(blockData, nil)

	result, err := committer.getSequentialBlockDataToCommit(context.Background())

	assert.NoError(t, err)
	assert.Nil(t, result)
}

func TestHandleMissingStagingDataIsPolledWithCorrectBatchSize(t *testing.T) {
	defer func() { config.Cfg = config.Config{} }()
	config.Cfg.Committer.BlocksPerCommit = 5
	config.Cfg.Poller.BlocksPerPoll = 3

	mockRPC := mocks.NewMockIRPCClient(t)
	mockStorage, mockMainStorage, mockStagingStorage := createMockStorage(t)

	committer := NewCommitter(mockRPC, mockStorage)
	committer.workMode = WorkModeBackfill

	chainID := big.NewInt(1)
	mockRPC.EXPECT().GetChainID().Return(chainID)
	mockRPC.EXPECT().GetBlocksPerRequest().Return(rpc.BlocksPerRequestConfig{
		Blocks: 3,
	})
	mockRPC.EXPECT().GetFullBlocks(context.Background(), []*big.Int{big.NewInt(0), big.NewInt(1), big.NewInt(2)}).Return([]rpc.GetFullBlockResult{
		{BlockNumber: big.NewInt(0), Data: common.BlockData{Block: common.Block{Number: big.NewInt(0)}}},
		{BlockNumber: big.NewInt(1), Data: common.BlockData{Block: common.Block{Number: big.NewInt(1)}}},
		{BlockNumber: big.NewInt(2), Data: common.BlockData{Block: common.Block{Number: big.NewInt(2)}}},
	})
	mockStagingStorage.EXPECT().InsertStagingData(mock.Anything).Return(nil)

	mockMainStorage.EXPECT().GetMaxBlockNumber(chainID).Return(big.NewInt(0), nil)
	expectedEndBlock := big.NewInt(4)
	mockStagingStorage.EXPECT().GetLastStagedBlockNumber(chainID, expectedEndBlock, big.NewInt(0)).Return(big.NewInt(20), nil)

	blockData := []common.BlockData{}
	mockStagingStorage.EXPECT().GetStagingData(&storage.QueryFilter{
		ChainID:      chainID,
		BlockNumbers: []*big.Int{big.NewInt(0), big.NewInt(1), big.NewInt(2), big.NewInt(3), big.NewInt(4)},
	}).Return(blockData, nil)

	result, err := committer.getSequentialBlockDataToCommit(context.Background())

	assert.NoError(t, err)
	assert.Nil(t, result)
}

// Additional error handling tests
func TestGetBlockNumbersToCommitWithError(t *testing.T) {
	mockRPC := mocks.NewMockIRPCClient(t)
	mockStorage, mockMainStorage, _ := createMockStorage(t)

	committer := NewCommitter(mockRPC, mockStorage)
	committer.workMode = WorkModeBackfill
	chainID := big.NewInt(1)

	mockRPC.EXPECT().GetChainID().Return(chainID)
	mockMainStorage.EXPECT().GetMaxBlockNumber(chainID).Return(nil, fmt.Errorf("storage error"))

	blockNumbers, err := committer.getBlockNumbersToCommit(context.Background())

	assert.Error(t, err)
	assert.Nil(t, blockNumbers)
	assert.Contains(t, err.Error(), "storage error")
}

func TestGetBlockNumbersToPublishWithError(t *testing.T) {
	mockRPC := mocks.NewMockIRPCClient(t)
	mockStorage, _, mockStagingStorage := createMockStorage(t)

	committer := NewCommitter(mockRPC, mockStorage)
	committer.workMode = WorkModeBackfill
	chainID := big.NewInt(1)

	mockRPC.EXPECT().GetChainID().Return(chainID)
	mockStagingStorage.EXPECT().GetLastPublishedBlockNumber(chainID).Return(nil, fmt.Errorf("staging error"))

	blockNumbers, err := committer.getBlockNumbersToPublish(context.Background())

	assert.Error(t, err)
	assert.Nil(t, blockNumbers)
	assert.Contains(t, err.Error(), "staging error")
}

func TestGetBlockToCommitUntilWithError(t *testing.T) {
	mockRPC := mocks.NewMockIRPCClient(t)
	mockStorage, _, _ := createMockStorage(t)

	committer := NewCommitter(mockRPC, mockStorage)
	committer.workMode = WorkModeLive
	committer.blocksPerCommit = 100

	latestCommittedBlockNumber := big.NewInt(1000)
	mockRPC.EXPECT().GetLatestBlockNumber(context.Background()).Return(nil, fmt.Errorf("RPC error"))

	endBlock, err := committer.getBlockToCommitUntil(context.Background(), latestCommittedBlockNumber)

	assert.Error(t, err)
	assert.Nil(t, endBlock)
	assert.Contains(t, err.Error(), "RPC error")
}

func TestFetchBlockDataWithError(t *testing.T) {
	mockRPC := mocks.NewMockIRPCClient(t)
	mockStorage, _, mockStagingStorage := createMockStorage(t)

	committer := NewCommitter(mockRPC, mockStorage)
	committer.workMode = WorkModeBackfill
	chainID := big.NewInt(1)

	blockNumbers := []*big.Int{big.NewInt(101), big.NewInt(102)}

	mockRPC.EXPECT().GetChainID().Return(chainID)
	mockStagingStorage.EXPECT().GetStagingData(&storage.QueryFilter{
		ChainID:      chainID,
		BlockNumbers: blockNumbers,
	}).Return(nil, fmt.Errorf("staging error"))

	result, err := committer.fetchBlockData(context.Background(), blockNumbers)

	assert.Error(t, err)
	assert.Nil(t, result)
	assert.Contains(t, err.Error(), "staging error")
}

func TestCommitWithError(t *testing.T) {
	mockRPC := mocks.NewMockIRPCClient(t)
	mockStorage, mockMainStorage, _ := createMockStorage(t)

	committer := NewCommitter(mockRPC, mockStorage)
	committer.workMode = WorkModeBackfill

	chainID := big.NewInt(1)
	blockData := []common.BlockData{
		{Block: common.Block{ChainID: chainID, Number: big.NewInt(101)}},
		{Block: common.Block{ChainID: chainID, Number: big.NewInt(102)}},
	}

	mockMainStorage.EXPECT().InsertBlockData(blockData).Return(fmt.Errorf("insert error"))

	err := committer.commit(blockData)

	assert.Error(t, err)
	assert.Contains(t, err.Error(), "insert error")
}

func TestPublishWithDisabledPublisher(t *testing.T) {
	mockRPC := mocks.NewMockIRPCClient(t)
	mockStorage, _, mockStagingStorage := createMockStorage(t)

	committer := NewCommitter(mockRPC, mockStorage)
	committer.workMode = WorkModeBackfill
	committer.blocksPerCommit = 2 // Set small value for testing
	chainID := big.NewInt(1)

	mockRPC.EXPECT().GetChainID().Return(chainID)
	mockStagingStorage.EXPECT().GetLastPublishedBlockNumber(chainID).Return(big.NewInt(100), nil)

	blockData := []common.BlockData{
		{Block: common.Block{Number: big.NewInt(101)}},
		{Block: common.Block{Number: big.NewInt(102)}},
	}
	mockStagingStorage.EXPECT().GetStagingData(&storage.QueryFilter{
		ChainID:      chainID,
		BlockNumbers: []*big.Int{big.NewInt(101), big.NewInt(102)},
	}).Return(blockData, nil)

	// Test that publish succeeds when publisher is disabled (default in test environment)
	// This verifies that the publish method handles the disabled publisher case correctly
	mockStagingStorage.EXPECT().SetLastPublishedBlockNumber(chainID, big.NewInt(102)).Return(nil)

	err := committer.publish(context.Background())

	assert.NoError(t, err)
}

func TestCleanupProcessedStagingBlocksWithError(t *testing.T) {
	mockRPC := mocks.NewMockIRPCClient(t)
	mockStorage, _, mockStagingStorage := createMockStorage(t)

	committer := NewCommitter(mockRPC, mockStorage)

	chainID := big.NewInt(1)
	committer.lastCommittedBlock.Store(100)
	committer.lastPublishedBlock.Store(90)

	mockRPC.EXPECT().GetChainID().Return(chainID)
	mockStagingStorage.EXPECT().DeleteOlderThan(chainID, big.NewInt(90)).Return(fmt.Errorf("delete error"))

	// Should not panic even with error
	committer.cleanupProcessedStagingBlocks()
}

func TestGetBlockNumbersToCommit_UsesCommitterCursorHigherThanMainMax(t *testing.T) {
	mockRPC := mocks.NewMockIRPCClient(t)
	mockMainStorage := mocks.NewMockIMainStorage(t)
	mockStagingStorage := mocks.NewMockIStagingStorage(t)
	mockOrchStorage := mocks.NewMockIOrchestratorStorage(t)

	mockStorage := storage.IStorage{
		MainStorage:         mockMainStorage,
		StagingStorage:      mockStagingStorage,
		OrchestratorStorage: mockOrchStorage,
	}

	committer := NewCommitter(mockRPC, mockStorage)
	committer.workMode = WorkModeLive
	committer.blocksPerCommit = 10
	chainID := big.NewInt(1)

	mockRPC.EXPECT().GetChainID().Return(chainID)
	mockMainStorage.EXPECT().GetMaxBlockNumber(chainID).Return(big.NewInt(100), nil)
	mockOrchStorage.EXPECT().GetLastCommittedBlockNumber(chainID).Return(big.NewInt(500), nil)
	mockRPC.EXPECT().GetLatestBlockNumber(context.Background()).Return(big.NewInt(505), nil)

	blockNumbers, err := committer.getBlockNumbersToCommit(context.Background())

	assert.NoError(t, err)
	assert.Equal(t, 5, len(blockNumbers))
	assert.Equal(t, big.NewInt(501), blockNumbers[0])
	assert.Equal(t, big.NewInt(505), blockNumbers[4])
}

func TestRunCommitCycle_LiveMode_AllEmptyRangeAdvancesCursor(t *testing.T) {
	mockRPC := mocks.NewMockIRPCClient(t)
	mockMainStorage := mocks.NewMockIMainStorage(t)
	mockStagingStorage := mocks.NewMockIStagingStorage(t)
	mockOrchStorage := mocks.NewMockIOrchestratorStorage(t)

	mockStorage := storage.IStorage{
		MainStorage:         mockMainStorage,
		StagingStorage:      mockStagingStorage,
		OrchestratorStorage: mockOrchStorage,
	}

	committer := NewCommitter(mockRPC, mockStorage)
	committer.workMode = WorkModeLive
	committer.blocksPerCommit = 5
	chainID := big.NewInt(1)

	expectedRange := []*big.Int{big.NewInt(101), big.NewInt(102), big.NewInt(103), big.NewInt(104), big.NewInt(105)}
	mockRPC.EXPECT().GetChainID().Return(chainID)
	mockMainStorage.EXPECT().GetMaxBlockNumber(chainID).Return(big.NewInt(100), nil)
	mockOrchStorage.EXPECT().GetLastCommittedBlockNumber(chainID).Return(big.NewInt(100), nil)
	mockRPC.EXPECT().GetLatestBlockNumber(context.Background()).Return(big.NewInt(105), nil)
	mockRPC.EXPECT().GetBlocksPerRequest().Return(rpc.BlocksPerRequestConfig{Blocks: 10, ConcurrentRequests: 1})
	// All 5 slots are finalized empty blocks -> RPC returns empty slice with no errors
	mockRPC.EXPECT().GetFullBlocks(context.Background(), expectedRange).Return([]rpc.GetFullBlockResult{})
	mockOrchStorage.EXPECT().SetLastCommittedBlockNumber(chainID, big.NewInt(105)).Return(nil)

	err := committer.runCommitCycle(context.Background())

	assert.NoError(t, err)
	assert.Equal(t, uint64(105), committer.lastCommittedBlock.Load())
	mockMainStorage.AssertNotCalled(t, "InsertBlockData", mock.Anything)
}

func TestRunCommitCycle_LiveMode_RPCFailureDoesNotAdvanceCursor(t *testing.T) {
	mockRPC := mocks.NewMockIRPCClient(t)
	mockMainStorage := mocks.NewMockIMainStorage(t)
	mockStagingStorage := mocks.NewMockIStagingStorage(t)
	mockOrchStorage := mocks.NewMockIOrchestratorStorage(t)

	mockStorage := storage.IStorage{
		MainStorage:         mockMainStorage,
		StagingStorage:      mockStagingStorage,
		OrchestratorStorage: mockOrchStorage,
	}

	committer := NewCommitter(mockRPC, mockStorage)
	committer.workMode = WorkModeLive
	committer.blocksPerCommit = 2
	chainID := big.NewInt(1)

	mockRPC.EXPECT().GetChainID().Return(chainID)
	mockMainStorage.EXPECT().GetMaxBlockNumber(chainID).Return(big.NewInt(100), nil)
	mockOrchStorage.EXPECT().GetLastCommittedBlockNumber(chainID).Return(big.NewInt(100), nil)
	mockRPC.EXPECT().GetLatestBlockNumber(context.Background()).Return(big.NewInt(102), nil)
	mockRPC.EXPECT().GetBlocksPerRequest().Return(rpc.BlocksPerRequestConfig{Blocks: 10, ConcurrentRequests: 1})
	mockRPC.EXPECT().GetFullBlocks(context.Background(), mock.Anything).Return([]rpc.GetFullBlockResult{
		{BlockNumber: big.NewInt(101), Error: fmt.Errorf("rpc timeout")},
		{BlockNumber: big.NewInt(102), Error: fmt.Errorf("rpc timeout")},
	})

	err := committer.runCommitCycle(context.Background())

	assert.Error(t, err)
	mockOrchStorage.AssertNotCalled(t, "SetLastCommittedBlockNumber", mock.Anything, mock.Anything)
	mockMainStorage.AssertNotCalled(t, "InsertBlockData", mock.Anything)
}

func TestRunCommitCycle_LiveMode_SparseBlocksCommittedAndCursorAdvancesToEnd(t *testing.T) {
	mockRPC := mocks.NewMockIRPCClient(t)
	mockMainStorage := mocks.NewMockIMainStorage(t)
	mockStagingStorage := mocks.NewMockIStagingStorage(t)
	mockOrchStorage := mocks.NewMockIOrchestratorStorage(t)

	mockStorage := storage.IStorage{
		MainStorage:         mockMainStorage,
		StagingStorage:      mockStagingStorage,
		OrchestratorStorage: mockOrchStorage,
	}

	committer := NewCommitter(mockRPC, mockStorage)
	committer.workMode = WorkModeLive
	committer.blocksPerCommit = 5
	chainID := big.NewInt(1)

	expectedRange := []*big.Int{big.NewInt(101), big.NewInt(102), big.NewInt(103), big.NewInt(104), big.NewInt(105)}
	mockRPC.EXPECT().GetChainID().Return(chainID)
	mockMainStorage.EXPECT().GetMaxBlockNumber(chainID).Return(big.NewInt(100), nil)
	mockOrchStorage.EXPECT().GetLastCommittedBlockNumber(chainID).Return(big.NewInt(100), nil)
	mockRPC.EXPECT().GetLatestBlockNumber(context.Background()).Return(big.NewInt(105), nil)
	mockRPC.EXPECT().GetBlocksPerRequest().Return(rpc.BlocksPerRequestConfig{Blocks: 10, ConcurrentRequests: 1})
	// Only slots 102 and 104 are non-empty; 101, 103, 105 are empty
	mockRPC.EXPECT().GetFullBlocks(context.Background(), expectedRange).Return([]rpc.GetFullBlockResult{
		{BlockNumber: big.NewInt(102), Data: common.BlockData{Block: common.Block{ChainID: chainID, Number: big.NewInt(102)}}},
		{BlockNumber: big.NewInt(104), Data: common.BlockData{Block: common.Block{ChainID: chainID, Number: big.NewInt(104)}}},
	})
	mockMainStorage.EXPECT().InsertBlockData(mock.MatchedBy(func(data []common.BlockData) bool {
		return len(data) == 2 && data[0].Block.Number.Int64() == 102 && data[1].Block.Number.Int64() == 104
	})).Return(nil)
	mockOrchStorage.EXPECT().SetLastCommittedBlockNumber(chainID, big.NewInt(105)).Return(nil)

	err := committer.runCommitCycle(context.Background())

	assert.NoError(t, err)
	assert.Equal(t, uint64(105), committer.lastCommittedBlock.Load())
}

func TestRunCommitCycle_BackfillMode_EmptyRangeWithinPollerCursorAdvancesCursor(t *testing.T) {
	mockRPC := mocks.NewMockIRPCClient(t)
	mockMainStorage := mocks.NewMockIMainStorage(t)
	mockStagingStorage := mocks.NewMockIStagingStorage(t)
	mockOrchStorage := mocks.NewMockIOrchestratorStorage(t)

	mockStorage := storage.IStorage{
		MainStorage:         mockMainStorage,
		StagingStorage:      mockStagingStorage,
		OrchestratorStorage: mockOrchStorage,
	}

	committer := NewCommitter(mockRPC, mockStorage)
	committer.workMode = WorkModeBackfill
	committer.blocksPerCommit = 10
	chainID := big.NewInt(1)

	mockRPC.EXPECT().GetChainID().Return(chainID)
	mockMainStorage.EXPECT().GetMaxBlockNumber(chainID).Return(big.NewInt(100), nil)
	mockOrchStorage.EXPECT().GetLastCommittedBlockNumber(chainID).Return(big.NewInt(100), nil)
	// Poller has scanned up to 103 -> Committer caps range to [101..103]
	mockOrchStorage.EXPECT().GetLastPolledBlockNumber(chainID).Return(big.NewInt(103), nil)
	mockStagingStorage.EXPECT().GetStagingData(&storage.QueryFilter{
		ChainID:      chainID,
		BlockNumbers: []*big.Int{big.NewInt(101), big.NewInt(102), big.NewInt(103)},
	}).Return([]common.BlockData{}, nil)
	mockOrchStorage.EXPECT().SetLastCommittedBlockNumber(chainID, big.NewInt(103)).Return(nil)

	err := committer.runCommitCycle(context.Background())

	assert.NoError(t, err)
	assert.Equal(t, uint64(103), committer.lastCommittedBlock.Load())
	mockMainStorage.AssertNotCalled(t, "InsertBlockData", mock.Anything)
}

func TestRunCommitCycle_LiveMode_CanceledContextDoesNotAdvanceCursor(t *testing.T) {
	mockRPC := mocks.NewMockIRPCClient(t)
	mockMainStorage := mocks.NewMockIMainStorage(t)
	mockStagingStorage := mocks.NewMockIStagingStorage(t)
	mockOrchStorage := mocks.NewMockIOrchestratorStorage(t)

	mockStorage := storage.IStorage{
		MainStorage:         mockMainStorage,
		StagingStorage:      mockStagingStorage,
		OrchestratorStorage: mockOrchStorage,
	}

	committer := NewCommitter(mockRPC, mockStorage)
	committer.workMode = WorkModeLive
	committer.blocksPerCommit = 3
	chainID := big.NewInt(1)

	ctx, cancel := context.WithCancel(context.Background())

	mockRPC.EXPECT().GetChainID().Return(chainID)
	mockMainStorage.EXPECT().GetMaxBlockNumber(chainID).Return(big.NewInt(100), nil)
	mockOrchStorage.EXPECT().GetLastCommittedBlockNumber(chainID).Return(big.NewInt(100), nil)
	mockRPC.EXPECT().GetLatestBlockNumber(ctx).Run(func(_ context.Context) {
		cancel()
	}).Return(big.NewInt(103), nil)
	mockRPC.EXPECT().GetBlocksPerRequest().Return(rpc.BlocksPerRequestConfig{Blocks: 10, ConcurrentRequests: 1})

	err := committer.runCommitCycle(ctx)

	assert.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, uint64(0), committer.lastCommittedBlock.Load())
	mockOrchStorage.AssertNotCalled(t, "SetLastCommittedBlockNumber", mock.Anything, mock.Anything)
}

func TestGetBlockNumbersToCommit_BackfillWaitsWhenPollerCursorZeroOrErrors(t *testing.T) {
	t.Run("poller cursor zero returns empty range", func(t *testing.T) {
		mockRPC := mocks.NewMockIRPCClient(t)
		mockMainStorage := mocks.NewMockIMainStorage(t)
		mockStagingStorage := mocks.NewMockIStagingStorage(t)
		mockOrchStorage := mocks.NewMockIOrchestratorStorage(t)

		mockStorage := storage.IStorage{
			MainStorage:         mockMainStorage,
			StagingStorage:      mockStagingStorage,
			OrchestratorStorage: mockOrchStorage,
		}

		committer := NewCommitter(mockRPC, mockStorage)
		committer.workMode = WorkModeBackfill
		committer.blocksPerCommit = 10
		chainID := big.NewInt(1)

		mockRPC.EXPECT().GetChainID().Return(chainID)
		mockMainStorage.EXPECT().GetMaxBlockNumber(chainID).Return(big.NewInt(100), nil)
		mockOrchStorage.EXPECT().GetLastCommittedBlockNumber(chainID).Return(big.NewInt(100), nil)
		mockOrchStorage.EXPECT().GetLastPolledBlockNumber(chainID).Return(big.NewInt(0), nil)

		blocks, err := committer.getBlockNumbersToCommit(context.Background())

		assert.NoError(t, err)
		assert.Empty(t, blocks)
	})

	t.Run("poller cursor read error returns error", func(t *testing.T) {
		mockRPC := mocks.NewMockIRPCClient(t)
		mockMainStorage := mocks.NewMockIMainStorage(t)
		mockStagingStorage := mocks.NewMockIStagingStorage(t)
		mockOrchStorage := mocks.NewMockIOrchestratorStorage(t)

		mockStorage := storage.IStorage{
			MainStorage:         mockMainStorage,
			StagingStorage:      mockStagingStorage,
			OrchestratorStorage: mockOrchStorage,
		}

		committer := NewCommitter(mockRPC, mockStorage)
		committer.workMode = WorkModeBackfill
		committer.blocksPerCommit = 10
		chainID := big.NewInt(1)

		mockRPC.EXPECT().GetChainID().Return(chainID)
		mockMainStorage.EXPECT().GetMaxBlockNumber(chainID).Return(big.NewInt(100), nil)
		mockOrchStorage.EXPECT().GetLastCommittedBlockNumber(chainID).Return(big.NewInt(100), nil)
		mockOrchStorage.EXPECT().GetLastPolledBlockNumber(chainID).Return(nil, fmt.Errorf("cursor read error"))

		blocks, err := committer.getBlockNumbersToCommit(context.Background())

		assert.Error(t, err)
		assert.Nil(t, blocks)
	})
}

func TestRunCommitCycle_LiveMode_CursorDBWriteFailureDoesNotStallNextCycle(t *testing.T) {
	mockRPC := mocks.NewMockIRPCClient(t)
	mockMainStorage := mocks.NewMockIMainStorage(t)
	mockStagingStorage := mocks.NewMockIStagingStorage(t)
	mockOrchStorage := mocks.NewMockIOrchestratorStorage(t)

	mockStorage := storage.IStorage{
		MainStorage:         mockMainStorage,
		StagingStorage:      mockStagingStorage,
		OrchestratorStorage: mockOrchStorage,
	}

	committer := NewCommitter(mockRPC, mockStorage)
	committer.workMode = WorkModeLive
	committer.blocksPerCommit = 3
	committer.lastCommittedBlock.Store(100)
	chainID := big.NewInt(1)
	expectedRange := []*big.Int{big.NewInt(101), big.NewInt(102), big.NewInt(103)}

	// Cycle 1: all-empty range, DB cursor write fails -> RAM lastCommittedBlock MUST stay 100.
	mockRPC.EXPECT().GetChainID().Return(chainID)
	mockMainStorage.EXPECT().GetMaxBlockNumber(chainID).Return(big.NewInt(100), nil).Twice()
	mockOrchStorage.EXPECT().GetLastCommittedBlockNumber(chainID).Return(big.NewInt(100), nil).Twice()
	mockRPC.EXPECT().GetLatestBlockNumber(context.Background()).Return(big.NewInt(103), nil).Twice()
	mockRPC.EXPECT().GetBlocksPerRequest().Return(rpc.BlocksPerRequestConfig{Blocks: 10, ConcurrentRequests: 1})
	mockRPC.EXPECT().GetFullBlocks(context.Background(), expectedRange).Return([]rpc.GetFullBlockResult{}).Twice()
	mockOrchStorage.EXPECT().SetLastCommittedBlockNumber(chainID, big.NewInt(103)).Return(fmt.Errorf("transient db error")).Once()
	mockOrchStorage.EXPECT().SetLastCommittedBlockNumber(chainID, big.NewInt(103)).Return(nil).Once()

	err1 := committer.runCommitCycle(context.Background())
	assert.Error(t, err1)
	assert.Equal(t, uint64(100), committer.lastCommittedBlock.Load())

	// Cycle 2: retries same range and succeeds without stalling.
	err2 := committer.runCommitCycle(context.Background())
	assert.NoError(t, err2)
	assert.Equal(t, uint64(103), committer.lastCommittedBlock.Load())
}

func TestRunCommitCycle_ValidatorRejectsBatch_DoesNotAdvanceCursor(t *testing.T) {
	defer func() { config.Cfg = config.Config{} }()
	config.Cfg.Validation.Mode = "strict"

	runCase := func(t *testing.T, batch []rpc.GetFullBlockResult) {
		mockRPC := mocks.NewMockIRPCClient(t)
		mockMainStorage := mocks.NewMockIMainStorage(t)
		mockStagingStorage := mocks.NewMockIStagingStorage(t)
		mockOrchStorage := mocks.NewMockIOrchestratorStorage(t)

		mockStorage := storage.IStorage{
			MainStorage:         mockMainStorage,
			StagingStorage:      mockStagingStorage,
			OrchestratorStorage: mockOrchStorage,
		}

		validator := NewValidator(mockRPC, mockStorage)
		committer := NewCommitter(mockRPC, mockStorage, WithValidator(validator))
		committer.workMode = WorkModeLive
		committer.blocksPerCommit = 2
		chainID := big.NewInt(1)
		expectedRange := []*big.Int{big.NewInt(101), big.NewInt(102)}

		mockRPC.EXPECT().GetChainID().Return(chainID)
		mockMainStorage.EXPECT().GetMaxBlockNumber(chainID).Return(big.NewInt(100), nil)
		mockOrchStorage.EXPECT().GetLastCommittedBlockNumber(chainID).Return(big.NewInt(100), nil)
		mockRPC.EXPECT().GetLatestBlockNumber(context.Background()).Return(big.NewInt(102), nil)
		mockRPC.EXPECT().GetBlocksPerRequest().Return(rpc.BlocksPerRequestConfig{Blocks: 10, ConcurrentRequests: 1})
		mockRPC.EXPECT().GetFullBlocks(context.Background(), expectedRange).Return(batch)

		err := committer.runCommitCycle(context.Background())
		assert.Error(t, err)
		mockMainStorage.AssertNotCalled(t, "InsertBlockData", mock.Anything)
		mockOrchStorage.AssertNotCalled(t, "SetLastCommittedBlockNumber", mock.Anything, mock.Anything)
	}

	chainID := big.NewInt(1)
	invalidBlock := rpc.GetFullBlockResult{
		BlockNumber: big.NewInt(101),
		Data: common.BlockData{
			Block:        common.Block{ChainID: chainID, Number: big.NewInt(101), TransactionCount: 2},
			Transactions: []common.Transaction{}, // mismatch: 2 != 0
		},
	}
	validBlock := rpc.GetFullBlockResult{
		BlockNumber: big.NewInt(102),
		Data: common.BlockData{
			Block:        common.Block{ChainID: chainID, Number: big.NewInt(102), TransactionCount: 1},
			Transactions: []common.Transaction{{Hash: "0x1"}},
		},
	}

	t.Run("all invalid blocks", func(t *testing.T) {
		runCase(t, []rpc.GetFullBlockResult{invalidBlock})
	})

	t.Run("mixed valid and invalid blocks", func(t *testing.T) {
		runCase(t, []rpc.GetFullBlockResult{invalidBlock, validBlock})
	})
}

func TestHandleMissingStagingData_DoesNotTouchPollerCursor(t *testing.T) {
	mockRPC := mocks.NewMockIRPCClient(t)
	mockMainStorage := mocks.NewMockIMainStorage(t)
	mockStagingStorage := mocks.NewMockIStagingStorage(t)
	mockOrchStorage := mocks.NewMockIOrchestratorStorage(t)

	mockStorage := storage.IStorage{
		MainStorage:         mockMainStorage,
		StagingStorage:      mockStagingStorage,
		OrchestratorStorage: mockOrchStorage,
	}

	committer := NewCommitter(mockRPC, mockStorage)
	chainID := big.NewInt(1)
	missingRange := []*big.Int{big.NewInt(51), big.NewInt(52)}

	mockRPC.EXPECT().GetChainID().Return(chainID)
	mockStagingStorage.EXPECT().GetLastStagedBlockNumber(chainID, big.NewInt(52), big.NewInt(0)).Return(big.NewInt(200), nil)
	mockRPC.EXPECT().GetBlocksPerRequest().Return(rpc.BlocksPerRequestConfig{Blocks: 10, ConcurrentRequests: 1})
	mockRPC.EXPECT().GetFullBlocks(context.Background(), missingRange).Return([]rpc.GetFullBlockResult{
		{
			BlockNumber: big.NewInt(51),
			Data: common.BlockData{
				Block: common.Block{ChainID: chainID, Number: big.NewInt(51)},
			},
		},
	})
	mockStagingStorage.EXPECT().InsertStagingData(mock.Anything).Return(nil)

	committer.handleMissingStagingData(context.Background(), missingRange)

	mockOrchStorage.AssertNotCalled(t, "SetLastPolledBlockNumber", mock.Anything, mock.Anything)
}
