package storage

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"io"
	"math/big"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeQueryCall struct {
	query string
	args  []driver.NamedValue
}

type fakeQueryHandler func(query string, args []driver.NamedValue) (driver.Rows, error)
type fakeExecHandler func(query string, args []driver.NamedValue) (driver.Result, error)

type fakeDBDriver struct {
	mu           sync.Mutex
	queryHandler fakeQueryHandler
	execHandler  fakeExecHandler
	calls        []fakeQueryCall
}

func (d *fakeDBDriver) Open(_ string) (driver.Conn, error) {
	return &fakeDBConn{drv: d}, nil
}

type fakeDBConn struct {
	drv *fakeDBDriver
}

func (c *fakeDBConn) Prepare(_ string) (driver.Stmt, error) { return nil, driver.ErrSkip }
func (c *fakeDBConn) Close() error                          { return nil }
func (c *fakeDBConn) Begin() (driver.Tx, error)             { return nil, driver.ErrSkip }

func (c *fakeDBConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	c.drv.mu.Lock()
	c.drv.calls = append(c.drv.calls, fakeQueryCall{query: query, args: args})
	h := c.drv.queryHandler
	c.drv.mu.Unlock()
	if h == nil {
		return &fakeRows{}, nil
	}
	return h(query, args)
}

func (c *fakeDBConn) ExecContext(_ context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	c.drv.mu.Lock()
	c.drv.calls = append(c.drv.calls, fakeQueryCall{query: query, args: args})
	h := c.drv.execHandler
	c.drv.mu.Unlock()
	if h == nil {
		return driver.RowsAffected(1), nil
	}
	return h(query, args)
}

type fakeRows struct {
	cols []string
	data [][]driver.Value
	idx  int
}

func (r *fakeRows) Columns() []string { return r.cols }
func (r *fakeRows) Close() error      { return nil }
func (r *fakeRows) Next(dest []driver.Value) error {
	if r.idx >= len(r.data) {
		return io.EOF
	}
	copy(dest, r.data[r.idx])
	r.idx++
	return nil
}

var (
	fakeDriverCounter int
	fakeDriverMu      sync.Mutex
)

func newFakePostgresConnector(t *testing.T, qh fakeQueryHandler, eh fakeExecHandler) (*PostgresConnector, *fakeDBDriver) {
	t.Helper()
	fakeDriverMu.Lock()
	fakeDriverCounter++
	name := "fake_pg_sparse_" + big.NewInt(int64(fakeDriverCounter)).String()
	fakeDriverMu.Unlock()

	drv := &fakeDBDriver{queryHandler: qh, execHandler: eh}
	sql.Register(name, drv)

	db, err := sql.Open(name, "")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	return &PostgresConnector{db: db}, drv
}

func TestCalculateAverageBlockTime_FiltersByChainIDAndSubSecondPrecision(t *testing.T) {
	t0 := time.Date(2026, 12, 14, 10, 0, 0, 100_000_000, time.UTC)
	t1 := t0.Add(1600 * time.Millisecond) // 4 sparse slots (100 -> 104) => 0.4s/slot

	conn, drv := newFakePostgresConnector(t, func(query string, args []driver.NamedValue) (driver.Rows, error) {
		return &fakeRows{
			cols: []string{"block_number", "block_timestamp"},
			data: [][]driver.Value{
				{"104", t1},
				{"100", t0},
			},
		}, nil
	}, nil)

	avg, err := conn.calculateAverageBlockTime("1337", 100)
	require.NoError(t, err)
	assert.InDelta(t, 0.4, avg, 1e-6)

	require.Len(t, drv.calls, 1)
	assert.Contains(t, drv.calls[0].query, "WHERE chain_id = $1 AND transaction_count > 0")
	require.Len(t, drv.calls[0].args, 2)
	assert.Equal(t, "1337", drv.calls[0].args[0].Value)
	assert.Equal(t, int64(101), drv.calls[0].args[1].Value)
}

func TestGetAdjacentBlockNumbers_FirstMiddleAndLastBlock(t *testing.T) {
	t.Run("first block has nil prev and non-nil next", func(t *testing.T) {
		conn, _ := newFakePostgresConnector(t, func(query string, _ []driver.NamedValue) (driver.Rows, error) {
			if strings.Contains(query, "block_number < $2") {
				return &fakeRows{cols: []string{"block_number"}}, nil
			}
			return &fakeRows{
				cols: []string{"block_number"},
				data: [][]driver.Value{{"15"}},
			}, nil
		}, nil)

		prev, next, err := conn.GetAdjacentBlockNumbers(context.Background(), big.NewInt(1337), big.NewInt(0))
		require.NoError(t, err)
		assert.Nil(t, prev)
		assert.Equal(t, big.NewInt(15), next)
	})

	t.Run("last block has non-nil prev and nil next", func(t *testing.T) {
		conn, _ := newFakePostgresConnector(t, func(query string, _ []driver.NamedValue) (driver.Rows, error) {
			if strings.Contains(query, "block_number < $2") {
				return &fakeRows{
					cols: []string{"block_number"},
					data: [][]driver.Value{{"42"}},
				}, nil
			}
			return &fakeRows{cols: []string{"block_number"}}, nil
		}, nil)

		prev, next, err := conn.GetAdjacentBlockNumbers(context.Background(), big.NewInt(1337), big.NewInt(99))
		require.NoError(t, err)
		assert.Equal(t, big.NewInt(42), prev)
		assert.Nil(t, next)
	})
}

func TestSetCursorBlockNumber_UsesMonotonicGuard(t *testing.T) {
	conn, drv := newFakePostgresConnector(t, nil, func(_ string, _ []driver.NamedValue) (driver.Result, error) {
		return driver.RowsAffected(1), nil
	})

	err := conn.SetLastPolledBlockNumber(big.NewInt(1337), big.NewInt(500))
	require.NoError(t, err)
	require.Len(t, drv.calls, 1)
	assert.Contains(t, drv.calls[0].query, "WHERE cursors.cursor_value::NUMERIC < EXCLUDED.cursor_value::NUMERIC")
	assert.Equal(t, "1337", drv.calls[0].args[0].Value)
	assert.Equal(t, "poller", drv.calls[0].args[1].Value)
	assert.Equal(t, "500", drv.calls[0].args[2].Value)
}
