package worker

import (
	"context"
	"fmt"
	"math/big"
	"testing"

	"github.com/mezonai/mmn-tx-explorer/indexer/internal/common"
	"github.com/mezonai/mmn-tx-explorer/indexer/internal/rpc"
	"github.com/mezonai/mmn-tx-explorer/indexer/test/mocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

func TestProcessChunkWithRetry_SparseResultsRetriesActualFailedBlockNumber(t *testing.T) {
	mockRPC := mocks.NewMockIRPCClient(t)
	w := NewWorker(mockRPC)

	chunk := []*big.Int{big.NewInt(101), big.NewInt(102), big.NewInt(103), big.NewInt(104)}

	mockRPC.EXPECT().GetBlocksPerRequest().Return(rpc.BlocksPerRequestConfig{
		Blocks:             10,
		ConcurrentRequests: 1,
	})

	// Initial call on sparse chunk [101..104]: slots 101, 102, 104 are empty (omitted),
	// only slot 103 is returned at index 0 with a transient error.
	mockRPC.EXPECT().GetFullBlocks(mock.Anything, chunk).Return([]rpc.GetFullBlockResult{
		{
			BlockNumber: big.NewInt(103),
			Error:       fmt.Errorf("transient decode error"),
		},
	}).Once()

	// Worker MUST retry slot 103 (result.BlockNumber), NOT chunk[0] (slot 101).
	mockRPC.EXPECT().GetFullBlocks(mock.Anything, []*big.Int{big.NewInt(103)}).Return([]rpc.GetFullBlockResult{
		{
			BlockNumber: big.NewInt(103),
			Data: common.BlockData{
				Block: common.Block{Number: big.NewInt(103)},
			},
		},
	}).Once()

	results := w.Run(context.Background(), chunk)

	assert.Len(t, results, 1)
	assert.NoError(t, results[0].Error)
	assert.Equal(t, big.NewInt(103), results[0].BlockNumber)
	mockRPC.AssertExpectations(t)
}

func TestWorkerRun_CanceledContextReturnsNil(t *testing.T) {
	mockRPC := mocks.NewMockIRPCClient(t)
	w := NewWorker(mockRPC)

	mockRPC.EXPECT().GetBlocksPerRequest().Return(rpc.BlocksPerRequestConfig{
		Blocks:             10,
		ConcurrentRequests: 1,
	})

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	results := w.Run(ctx, []*big.Int{big.NewInt(101), big.NewInt(102)})

	assert.Nil(t, results)
	mockRPC.AssertNotCalled(t, "GetFullBlocks", mock.Anything, mock.Anything)
}
