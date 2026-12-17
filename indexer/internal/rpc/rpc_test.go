package rpc

import (
	"fmt"
	"math/big"
	"testing"

	pb "github.com/mezonai/mmn-tx-explorer/indexer/proto"
	"github.com/stretchr/testify/assert"
)

func TestConvertPBBlocksToBatchResults_MapsByActualSlot(t *testing.T) {
	pbBlocks := []*pb.Block{
		{
			Slot:      10,
			Hash:      []byte{0x0a},
			PrevHash:  []byte{0x09},
			Timestamp: 1700000000,
			LeaderId:  "leader-1",
		},
		nil,
		{
			Slot:      42,
			Hash:      []byte{0x2a},
			PrevHash:  []byte{0x29},
			Timestamp: 1700000010,
			LeaderId:  "leader-2",
		},
	}

	rawBlocks := convertPBBlocksToBatchResults(pbBlocks)
	assert.Len(t, rawBlocks, 2)
	assert.Equal(t, big.NewInt(10), rawBlocks[0].Key)
	assert.Equal(t, big.NewInt(42), rawBlocks[1].Key)

	serialized := SerializeFullBlocks(big.NewInt(1337), rawBlocks, nil, nil, nil)
	assert.Len(t, serialized, 2)
	assert.NoError(t, serialized[0].Error)
	assert.NoError(t, serialized[1].Error)
	assert.Equal(t, big.NewInt(10), serialized[0].BlockNumber)
	assert.Equal(t, big.NewInt(10), serialized[0].Data.Block.Number)
	assert.Equal(t, big.NewInt(42), serialized[1].BlockNumber)
	assert.Equal(t, big.NewInt(42), serialized[1].Data.Block.Number)
}

func TestConvertPBBlocksToBatchResults_AllEmptyReturnsEmptySlice(t *testing.T) {
	rawBlocks := convertPBBlocksToBatchResults([]*pb.Block{})
	assert.Empty(t, rawBlocks)
}

func TestMakeFullBlockErrorResults_MatchesRequestedBlocks(t *testing.T) {
	req := []*big.Int{big.NewInt(100), big.NewInt(101), big.NewInt(102)}
	rpcErr := fmt.Errorf("connection reset")

	results := makeFullBlockErrorResults(req, rpcErr)
	assert.Len(t, results, 3)
	for i, bn := range req {
		assert.Equal(t, bn, results[i].BlockNumber)
		assert.Equal(t, rpcErr, results[i].Error)
	}
}
