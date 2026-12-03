package storage

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestBuildWhereClause_RejectsNonIdentifierFilterKey(t *testing.T) {
	p := &PostgresConnector{}
	payloads := []string{
		"(hash)",
		"hash--",
		"hash OR TRUE",
		"hash;",
		"Hash",
		"hash ",
	}
	for _, key := range payloads {
		where, args := p.buildWhereClauseWithNamedArgs(&QueryFilter{
			FilterParams: map[string]string{key: "x"},
		})
		assert.Equal(t, "FALSE", where, "key %q", key)
		assert.Empty(t, args, "key %q", key)
	}
}

func TestBuildWhereClause_AllowsValidFilterKeys(t *testing.T) {
	p := &PostgresConnector{}
	where, args := p.buildWhereClauseWithNamedArgs(&QueryFilter{
		FilterParams: map[string]string{
			"from_address":              "0xabc",
			"transaction_timestamp_gte": "1700000000",
			"transaction_count_gt":      "0",
		},
	})
	assert.Contains(t, where, "from_address = @from_address")
	assert.Contains(t, where, "transaction_timestamp >= to_timestamp(@transaction_timestamp)")
	assert.Contains(t, where, "transaction_count > @transaction_count")
	assert.NotContains(t, strings.ToUpper(where), "FALSE")
	assert.Len(t, args, 3)
}
