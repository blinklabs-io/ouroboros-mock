// Copyright 2026 Blink Labs Software
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package ledgerstate_test

import (
	"math/big"
	"testing"

	"github.com/blinklabs-io/gouroboros/ledger/common"
	"github.com/blinklabs-io/ouroboros-mock/conformance"
	mockledger "github.com/blinklabs-io/ouroboros-mock/ledger"
	"github.com/blinklabs-io/ouroboros-mock/ledgerstate"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestParseInitialStateKeepsAllZeroCredentials requires a well-formed
// credential to parse whatever its hash is: the encoder accepts an all-zero
// hash, so the parser must not read it as a failed extraction.
func TestParseInitialStateKeepsAllZeroCredentials(t *testing.T) {
	t.Parallel()

	for name, credType := range map[string]uint{
		"key":    common.CredentialTypeAddrKeyHash,
		"script": common.CredentialTypeScriptHash,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			poolID := common.PoolKeyHash(fill28(1))
			zero := common.Credential{CredType: credType}
			raw, err := ledgerstate.NewEpochState{
				CertState: ledgerstate.CertState{
					Accounts: []ledgerstate.Account{{Credential: zero, Rewards: 7}},
					Pools: []ledgerstate.Pool{{
						Operator: poolID, Margin: big.NewRat(0, 1), RewardAccount: zero,
					}},
				},
				Governance: ledgerstate.Governance{CurrentPParams: testPParams()},
			}.Encode()
			require.NoError(t, err)

			parsed, err := conformance.ParseInitialState(raw)
			require.NoError(t, err)
			key := mockledger.NewRewardAccountKey(zero)
			assert.Equal(t, map[common.PoolKeyHash]mockledger.RewardAccountKey{poolID: key}, parsed.PoolRewardAccounts)
			assert.Equal(t, map[mockledger.RewardAccountKey]bool{key: true}, parsed.StakeRegistrationsByCredential)
			assert.Equal(t, map[mockledger.RewardAccountKey]uint64{key: 7}, parsed.RewardAccountBalances)
		})
	}
}
