package common

import "testing"

func TestIsValueTransferType(t *testing.T) {
	cases := map[int32]bool{
		TxTypeTransferByZk:  true,
		TxTypeTransferByKey: true,
		TxTypeUserContent:   false,
		3:                   false,
		-1:                  false,
	}
	for txType, want := range cases {
		if got := IsValueTransferType(txType); got != want {
			t.Errorf("IsValueTransferType(%d) = %v, want %v", txType, got, want)
		}
	}
}
