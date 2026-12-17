package storage

import (
	"context"
	"fmt"
	"math/big"
	"time"

	"sync"

	config "github.com/mezonai/mmn-tx-explorer/indexer/configs"
	"github.com/mezonai/mmn-tx-explorer/indexer/internal/common"
	pb "github.com/mezonai/mmn-tx-explorer/indexer/proto"
	"github.com/rs/zerolog/log"
)

var (
	storageOnce sync.Once
	mainStorage IMainStorage
	storageErr  error
)

type QueryFilter struct {
	ChainID             *big.Int
	BlockNumbers        []*big.Int
	StartBlock          *big.Int
	EndBlock            *big.Int
	FilterParams        map[string]string
	GroupBy             []string
	SortBy              string
	SortOrder           string
	Page                int
	Limit               int
	Offset              int
	Aggregates          []string // e.g., ["COUNT(*) AS count", "SUM(amount) AS total_amount"]
	FromAddress         string
	ContractAddress     string
	WalletAddress       string
	Signature           string
	ForceConsistentData bool
}

type TransfersQueryFilter struct {
	ChainID          *big.Int
	TokenTypes       []string
	TokenAddress     string
	WalletAddress    string
	TokenIds         []*big.Int
	TransactionHash  string
	StartBlockNumber *big.Int
	EndBlockNumber   *big.Int
	GroupBy          []string
	SortBy           string
	SortOrder        string // "ASC" or "DESC"
	Page             int
	Limit            int
	Offset           int
}

type BalancesQueryFilter struct {
	ChainID      *big.Int
	TokenTypes   []string
	TokenAddress string
	Owner        string
	TokenIds     []*big.Int
	ZeroBalance  bool
	GroupBy      []string
	SortBy       string
	SortOrder    string
	Page         int
	Limit        int
	Offset       int
}

type QueryResult[T any] struct {
	// TODO: findout how to only allow Log/transaction arrays or split the result
	Data       []T                      `json:"data"`
	Aggregates []map[string]interface{} `json:"aggregates"`
}

type IStorage struct {
	OrchestratorStorage IOrchestratorStorage
	MainStorage         IMainStorage
	StagingStorage      IStagingStorage
}

type IOrchestratorStorage interface {
	GetBlockFailures(qf *QueryFilter) ([]common.BlockFailure, error)
	StoreBlockFailures(failures []common.BlockFailure) error
	DeleteBlockFailures(failures []common.BlockFailure) error
	GetLastReorgCheckedBlockNumber(chainID *big.Int) (*big.Int, error)
	SetLastReorgCheckedBlockNumber(chainID *big.Int, blockNumber *big.Int) error
	GetLastCommittedBlockNumber(chainID *big.Int) (*big.Int, error)
	SetLastCommittedBlockNumber(chainID *big.Int, blockNumber *big.Int) error
	GetLastPolledBlockNumber(chainID *big.Int) (*big.Int, error)
	SetLastPolledBlockNumber(chainID *big.Int, blockNumber *big.Int) error
}

type IStagingStorage interface {
	InsertStagingData(data []common.BlockData) error
	GetStagingData(qf *QueryFilter) (data []common.BlockData, err error)
	DeleteStagingData(data []common.BlockData) error
	GetLastStagedBlockNumber(chainID *big.Int, rangeStart *big.Int, rangeEnd *big.Int) (maxBlockNumber *big.Int, err error)
	GetLastPublishedBlockNumber(chainID *big.Int) (maxBlockNumber *big.Int, err error)
	SetLastPublishedBlockNumber(chainID *big.Int, blockNumber *big.Int) error
	DeleteOlderThan(chainID *big.Int, blockNumber *big.Int) error
}

type IMainStorage interface {
	InsertBlockData(data []common.BlockData) error
	ReplaceBlockData(data []common.BlockData) ([]common.BlockData, error)

	GetBlocks(qf *QueryFilter, fields ...string) (blocks QueryResult[common.Block], err error)
	GetTransactions(ctx context.Context, qf *QueryFilter, fields ...string) (transactions QueryResult[common.Transaction], err error)
	GetAggregations(ctx context.Context, table string, qf *QueryFilter) (QueryResult[interface{}], error)
	GetMaxBlockNumber(chainID *big.Int) (maxBlockNumber *big.Int, err error)
	GetMaxBlockNumberInRange(chainID *big.Int, startBlock *big.Int, endBlock *big.Int) (maxBlockNumber *big.Int, err error)
	/**
	 * Get block headers ordered from latest to oldest.
	 */
	GetBlockHeadersDescending(chainID *big.Int, from *big.Int, to *big.Int) (blockHeaders []common.BlockHeader, err error)
	/**
	 * Gets only the data required for validation.
	 */
	GetValidationBlockData(chainID *big.Int, startBlock *big.Int, endBlock *big.Int) (blocks []common.BlockData, err error)
	/**
	 * Finds missing block numbers in a range. Block numbers should be sequential.
	 */
	FindMissingBlockNumbers(chainID *big.Int, startBlock *big.Int, endBlock *big.Int) (blockNumbers []*big.Int, err error)
	/**
	 * Gets full block data with transactions, logs and traces.
	 */
	GetFullBlockData(chainID *big.Int, blockNumbers []*big.Int) (blocks []common.BlockData, err error)
	/**
	 * Gets the count of items in a table.
	 */
	GetCount(ctx context.Context, table string, qf *QueryFilter) (uint64, error)

	/**
	*Gets dashboard stats (totalBlocks, totalTransactions, totalWallets, averageBlockTime, totalGiveCoffee) in a single call.
	 */
	GetDashboardStats(ctx context.Context, qf *QueryFilter) (totalBlocks uint64, totalTransactions uint64, totalWallets uint64, averageBlockTime float64, totalGiveCoffee uint64, totalP2POfferAvailable float64, totalOffers uint64, err error)

	/**
	 * Gets pending transactions from MMN service.
	 */
	GetPendingTransactions(ctx context.Context) (*pb.GetPendingTransactionsResponse, error)

	/**
	 * Optimized methods for pagination
	 */
	GetTransactionsByWalletPaginated(ctx context.Context, walletAddress string, limit, offset int, sortOrder string, startTime, endTime int64) ([]common.Transaction, error)
	GetTransactionsByWalletCount(ctx context.Context, walletAddress string, startTime, endTime int64) (uint64, error)
	GetTotalTransactions(ctx context.Context) (uint64, error)

	/**
	 * Timestamp-based cursor pagination methods for transactions
	 */
	GetTransactionsByWalletWithTimestamp(ctx context.Context, walletAddress string, limit int, timestampLt time.Time, lastHash string) ([]common.Transaction, error)
	GetTransactionsByFromAddressWithTimestamp(ctx context.Context, fromAddress string, limit int, timestampLt time.Time, lastHash string) ([]common.Transaction, error)
	GetTransactionsByToAddressWithTimestamp(ctx context.Context, toAddress string, limit int, timestampLt time.Time, lastHash string) ([]common.Transaction, error)

	/**
	 * Recalculates and updates all statistics in the stats table
	 */
	RecalculateStats(ctx context.Context) error

	/**
	 * CSV Export: Get all transactions for a wallet (no pagination)
	 */
	GetAllTransactionsByWallet(ctx context.Context, walletAddress string, startTime, endTime int64, sortBy, sortOrder string) ([]common.Transaction, error)

	/**
	 * Returns the nearest previous and next indexed non-empty block numbers around blockNumber.
	 */
	GetAdjacentBlockNumbers(ctx context.Context, chainID, blockNumber *big.Int) (prevBlock *big.Int, nextBlock *big.Int, err error)
}

func NewStorageConnector(cfg *config.StorageConfig) (IStorage, error) {
	var storage IStorage
	var err error

	storage.OrchestratorStorage, err = NewConnector[IOrchestratorStorage](&cfg.Orchestrator)
	if err != nil {
		return IStorage{}, fmt.Errorf("failed to create orchestrator storage: %w", err)
	}

	storage.MainStorage, err = NewConnector[IMainStorage](&cfg.Main)
	if err != nil {
		return IStorage{}, fmt.Errorf("failed to create main storage: %w", err)
	}

	storage.StagingStorage, err = NewConnector[IStagingStorage](&cfg.Staging)
	if err != nil {
		return IStorage{}, fmt.Errorf("failed to create staging storage: %w", err)
	}

	return storage, nil
}

func NewConnector[T any](cfg *config.StorageConnectionConfig) (T, error) {
	var conn interface{}
	var err error

	if cfg.Postgres != nil {
		conn, err = NewPostgresConnector(cfg.Postgres)
	} else {
		return *new(T), fmt.Errorf("no storage driver configured")
	}

	if err != nil {
		return *new(T), err
	}

	typedConn, ok := conn.(T)
	if !ok {
		return *new(T), fmt.Errorf("connector does not implement the required interface")
	}

	return typedConn, nil
}

func GetMainStorage() (IMainStorage, error) {
	storageOnce.Do(func() {
		if config.Cfg.Storage.Main.Postgres != nil {
			mainStorage, storageErr = NewConnector[IMainStorage](&config.Cfg.Storage.Main)
			if storageErr != nil {
				log.Error().Err(storageErr).Msg("Error creating storage connector")
			}
		} else {
			storageErr = fmt.Errorf("no main storage driver configured")
		}
	})

	return mainStorage, storageErr
}
