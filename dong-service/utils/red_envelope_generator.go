package utils

import (
	"fmt"
	"math"
	"math/rand"
)

// internalGenerate expects parameters already checked by ValidateRandomSplit and
// maxAmount clamped to the largest amount a single claim can receive; that keeps
// every product below totalClaims*totalAmount, which ValidateRandomSplit bounds.
func internalGenerate(totalAmount, minAmount, maxAmount int64, totalClaims int) []int64 {
	amounts := make([]int64, totalClaims)
	remainingAmount := totalAmount
	remainingClaims := totalClaims

	for i := 0; i < totalClaims-1; i++ {
		avgRemaining := remainingAmount / int64(remainingClaims)
		maxAllowed := avgRemaining * 2

		guaranteedFutureAmount := int64(remainingClaims-1) * minAmount
		currentMax := remainingAmount - guaranteedFutureAmount

		minAllowed := minAmount
		guaranteedFutureAmountMin := int64(remainingClaims-1) * maxAmount
		currentMin := remainingAmount - guaranteedFutureAmountMin

		if maxAllowed > currentMax {
			maxAllowed = currentMax
		}

		if maxAllowed > maxAmount {
			maxAllowed = maxAmount
		}

		if maxAllowed < minAmount {
			maxAllowed = minAmount
		}

		if minAllowed < currentMin {
			minAllowed = currentMin
		}

		randomAmount := int64(0)
		if maxAllowed >= minAllowed {
			randomAmount = rand.Int63n(maxAllowed-minAllowed+1) + minAllowed
		} else {
			randomAmount = minAllowed
		}

		amounts[i] = randomAmount
		remainingAmount -= randomAmount
		remainingClaims--
	}

	amounts[totalClaims-1] = remainingAmount
	return amounts
}

// ValidateRandomSplit reports whether totalAmount can be split into totalClaims
// amounts that each fall within [minAmount, maxAmount]. Every amount must be at
// least 1, so no single amount can exceed totalAmount. Range checks divide
// instead of multiply so that large inputs cannot overflow int64.
func ValidateRandomSplit(totalAmount, minAmount, maxAmount, totalClaims int64) error {
	if totalAmount < 1 {
		return fmt.Errorf("totalAmount (%d) must be at least 1", totalAmount)
	}
	if totalClaims < 1 {
		return fmt.Errorf("totalClaims (%d) must be at least 1", totalClaims)
	}
	if minAmount < 1 {
		return fmt.Errorf("minAmount (%d) must be at least 1", minAmount)
	}
	if minAmount > maxAmount {
		return fmt.Errorf("minAmount (%d) must not exceed maxAmount (%d)", minAmount, maxAmount)
	}
	if totalAmount > math.MaxInt64/totalClaims {
		return fmt.Errorf("totalAmount (%d) is too large to split into %d claims", totalAmount, totalClaims)
	}
	if minAmount > totalAmount/totalClaims {
		return fmt.Errorf("totalAmount (%d) not enough to divide at least %d by %d people", totalAmount, minAmount, totalClaims)
	}
	if maxAmount < ceilDiv(totalAmount, totalClaims) {
		return fmt.Errorf("totalAmount (%d) exceeds maximum distributable amount (%d * %d = %d)", totalAmount, totalClaims, maxAmount, totalClaims*maxAmount)
	}
	return nil
}

func GenerateRandomAmounts(totalAmount, minAmount, maxAmount int64, totalClaims int) ([]int64, error) {
	if err := ValidateRandomSplit(totalAmount, minAmount, maxAmount, int64(totalClaims)); err != nil {
		return nil, fmt.Errorf("invalid parameters: %w", err)
	}

	if minAmount == maxAmount {
		amounts := make([]int64, totalClaims)
		for i := range amounts {
			amounts[i] = minAmount
		}
		return amounts, nil
	}

	if largestClaim := totalAmount - int64(totalClaims-1)*minAmount; maxAmount > largestClaim {
		maxAmount = largestClaim
	}

	amounts := internalGenerate(totalAmount, minAmount, maxAmount, totalClaims)
	rand.Shuffle(len(amounts), func(i, j int) {
		amounts[i], amounts[j] = amounts[j], amounts[i]
	})

	return amounts, nil
}

// GenerateEqualAmounts splits totalAmount into totalClaims amounts that differ by
// at most 1. Every amount is at least 1.
func GenerateEqualAmounts(totalAmount, totalClaims int64) ([]int64, error) {
	if totalClaims < 1 {
		return nil, fmt.Errorf("totalClaims (%d) must be at least 1", totalClaims)
	}
	if totalAmount < totalClaims {
		return nil, fmt.Errorf("totalAmount (%d) must be at least totalClaims (%d)", totalAmount, totalClaims)
	}

	baseAmount := totalAmount / totalClaims
	remainder := totalAmount % totalClaims

	amounts := make([]int64, totalClaims)
	for i := range amounts {
		amounts[i] = baseAmount
		if int64(i) < remainder {
			amounts[i]++
		}
	}
	return amounts, nil
}

func ceilDiv(a, b int64) int64 {
	q := a / b
	if a%b != 0 {
		q++
	}
	return q
}
