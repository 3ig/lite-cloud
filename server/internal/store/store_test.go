package store

import (
	"testing"

	"golang.org/x/crypto/bcrypt"
)

// Logins for unknown users must cost as much as real ones, or response times
// reveal which usernames exist.
func TestDecoyHashMatchesRealCost(t *testing.T) {
	cost, err := bcrypt.Cost(decoyHash())
	if err != nil {
		t.Fatal(err)
	}
	if cost != BcryptCost {
		t.Fatalf("decoy hash cost %d, real hashes use %d", cost, BcryptCost)
	}
}
