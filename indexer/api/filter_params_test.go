package api

import (
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseQueryParams_RejectsInvalidFilterKey(t *testing.T) {
	keys := []string{
		"filter_(hash)",
		"filter_hash--",
		"filter_hash OR 1=1",
		"filter_Hash",
		"filter_",
	}
	for _, key := range keys {
		q := url.Values{}
		q.Set(key, "x")
		req := httptest.NewRequest("GET", "/1337/transactions?"+q.Encode(), nil)
		_, err := ParseQueryParams(req)
		assert.Error(t, err, "key %q", key)
	}
}

func TestParseQueryParams_AcceptsValidFilterKeys(t *testing.T) {
	req := httptest.NewRequest("GET",
		"/1337/transactions?filter_from_address=0xabc&filter_block_timestamp_gte=1700000000&filter_event_name=foo", nil)
	params, err := ParseQueryParams(req)
	require.NoError(t, err)
	assert.Equal(t, "0xabc", params.FilterParams["from_address"])
	assert.Equal(t, "1700000000", params.FilterParams["block_timestamp_gte"])
	assert.Equal(t, "foo", params.FilterParams["data"])
}
