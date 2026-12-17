package handlers

import (
	"fmt"
	"math/big"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/mezonai/mmn-tx-explorer/indexer/api"
	"github.com/mezonai/mmn-tx-explorer/indexer/internal/common"
	"github.com/mezonai/mmn-tx-explorer/indexer/internal/storage"
	"github.com/rs/zerolog/log"
)

// BlockDetailResponse represents the response structure for block detail
type BlockDetailResponse struct {
	Data struct {
		Block           common.BlockModel `json:"block"`
		PrevBlockNumber *uint64           `json:"prev_block_number,omitempty"`
		NextBlockNumber *uint64           `json:"next_block_number,omitempty"`
	} `json:"data"`
}

// TransactionDetailResponse represents the response structure for transaction detail
type TransactionDetailResponse struct {
	Data struct {
		Transaction common.TransactionModel `json:"transaction"`
	} `json:"data"`
}

// InternalTransactionDetailResponse represents the response structure for internal transaction detail
type InternalTransactionDetailResponse struct {
	Data struct {
		Transaction common.BaseTransactionModel `json:"transaction"`
	} `json:"data"`
}

// GetBlockDetail godoc
// @Summary Get block detail
// @Description Retrieve detailed information about a specific block including all transactions
// @Tags detail
// @Accept json
// @Produce json
// @Security BasicAuth
// @Param chainId path string true "Chain ID"
// @Param blockNumber path string true "Block number"
// @Success 200 {object} BlockDetailResponse
// @Failure 400 {object} api.Error
// @Failure 401 {object} api.Error
// @Failure 404 {object} api.Error
// @Failure 500 {object} api.Error
// @Router /{chainId}/blocks/{blockNumber}/detail [get]
func GetBlockDetail(c *gin.Context) {
	handleBlockDetailRequest(c)
}

// GetTransactionDetail godoc
// @Summary Get transaction detail
// @Description Retrieve detailed information about a specific transaction including logs and traces
// @Tags detail
// @Accept json
// @Produce json
// @Security BasicAuth
// @Param chainId path string true "Chain ID"
// @Param txHash path string true "Transaction hash"
// @Success 200 {object} TransactionDetailResponse
// @Failure 400 {object} api.Error
// @Failure 401 {object} api.Error
// @Failure 404 {object} api.Error
// @Failure 500 {object} api.Error
// @Router /{chainId}/tx/{txHash}/detail [get]
func GetTransactionDetail(c *gin.Context) {
	handleTransactionDetailRequest(c, false)
}

// GetInternalTransactionDetail godoc
// @Summary Get internal transaction detail
// @Description Retrieve detailed information about a specific transaction without extra_info field (for internal use)
// @Tags detail
// @Accept json
// @Produce json
// @Security BasicAuth
// @Param chainId path string true "Chain ID"
// @Param txHash path string true "Transaction hash"
// @Success 200 {object} InternalTransactionDetailResponse
// @Failure 400 {object} api.Error
// @Failure 401 {object} api.Error
// @Failure 404 {object} api.Error
// @Failure 500 {object} api.Error
// @Router /{chainId}/internal/tx/{txHash}/detail [get]
func GetInternalTransactionDetail(c *gin.Context) {
	handleTransactionDetailRequest(c, true)
}

func handleBlockDetailRequest(c *gin.Context) {
	chainID, err := api.GetChainID(c)
	if err != nil {
		api.BadRequestErrorHandler(c, err)
		return
	}

	blockNumberStr := c.Param("blockNumber")
	if blockNumberStr == "" {
		api.BadRequestErrorHandler(c, fmt.Errorf("block number cannot be empty"))
		return
	}

	blockNumber, ok := new(big.Int).SetString(blockNumberStr, 10)
	if !ok || blockNumber.Sign() == -1 {
		api.BadRequestErrorHandler(c, fmt.Errorf("invalid block number '%s'", blockNumberStr))
		return
	}

	mainStorage, err := storage.GetMainStorage()
	if err != nil {
		log.Error().Err(err).Msg("Error getting main storage")
		api.InternalErrorHandler(c)
		return
	}

	// Get block details
	blockResult, err := mainStorage.GetBlocks(&storage.QueryFilter{
		ChainID:      chainID,
		BlockNumbers: []*big.Int{blockNumber},
		Limit:        1,
	})
	if err != nil {
		log.Error().Err(err).Msg("Error getting block details")
		api.InternalErrorHandler(c)
		return
	}

	if len(blockResult.Data) == 0 {
		api.NotFoundErrorHandler(c, fmt.Errorf("block %s not found", blockNumberStr))
		return
	}

	block := blockResult.Data[0].Serialize()

	var prevBlockNum, nextBlockNum *uint64
	prevBig, nextBig, adjErr := mainStorage.GetAdjacentBlockNumbers(c.Request.Context(), chainID, blockNumber)
	if adjErr != nil {
		log.Warn().Err(adjErr).Msgf("Error getting adjacent block numbers for block %s", blockNumberStr)
	} else {
		if prevBig != nil {
			v := prevBig.Uint64()
			prevBlockNum = &v
		}
		if nextBig != nil {
			v := nextBig.Uint64()
			nextBlockNum = &v
		}
	}

	// Initialize the BlockDetailResponse
	blockDetailResponse := BlockDetailResponse{
		Data: struct {
			Block           common.BlockModel `json:"block"`
			PrevBlockNumber *uint64           `json:"prev_block_number,omitempty"`
			NextBlockNumber *uint64           `json:"next_block_number,omitempty"`
		}{
			Block:           block,
			PrevBlockNumber: prevBlockNum,
			NextBlockNumber: nextBlockNum,
		},
	}

	c.JSON(http.StatusOK, blockDetailResponse)
}

func handleTransactionDetailRequest(c *gin.Context, isInternalUse bool) {
	chainID, err := api.GetChainID(c)
	if err != nil {
		api.BadRequestErrorHandler(c, err)
		return
	}

	txHash := c.Param("txHash")
	if txHash == "" {
		api.BadRequestErrorHandler(c, fmt.Errorf("transaction hash cannot be empty"))
		return
	}

	mainStorage, err := storage.GetMainStorage()
	if err != nil {
		log.Error().Err(err).Msg("Error getting main storage")
		api.InternalErrorHandler(c)
		return
	}

	ctx := c.Request.Context()
	// Get transaction details
	transactionResult, err := mainStorage.GetTransactions(ctx, &storage.QueryFilter{
		ChainID: chainID,
		FilterParams: map[string]string{
			"hash": txHash,
		},
		Limit: 1,
	})
	if err != nil {
		log.Error().Err(err).Msg("Error getting transaction details")
		api.InternalErrorHandler(c)
		return
	}

	if len(transactionResult.Data) == 0 {
		api.NotFoundErrorHandler(c, fmt.Errorf("transaction %s not found", txHash))
		return
	}

	if isInternalUse {
		transaction := transactionResult.Data[0].SerializeInternal()
		transactionDetailResponse := InternalTransactionDetailResponse{
			Data: struct {
				Transaction common.BaseTransactionModel `json:"transaction"`
			}{
				Transaction: transaction,
			},
		}
		c.JSON(http.StatusOK, transactionDetailResponse)
	} else {
		transaction := transactionResult.Data[0].Serialize()
		transactionDetailResponse := TransactionDetailResponse{
			Data: struct {
				Transaction common.TransactionModel `json:"transaction"`
			}{
				Transaction: transaction,
			},
		}
		c.JSON(http.StatusOK, transactionDetailResponse)
	}
}
