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

	"github.com/blinklabs-io/gouroboros/cbor"
	"github.com/blinklabs-io/gouroboros/ledger/common"
	"github.com/blinklabs-io/ouroboros-mock/ledgerstate"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestEncodeLargeMapsAreIndefiniteInLedgerOrder covers the ledger's switch to
// indefinite lengths above 23 entries and its script-first credential order.
func TestEncodeLargeMapsAreIndefiniteInLedgerOrder(t *testing.T) {
	t.Parallel()

	for _, count := range []int{23, 24} {
		accounts := []ledgerstate.Account{}
		for i := range count - 1 {
			accounts = append(accounts, ledgerstate.Account{Credential: keyCred(fill28(byte(i)))})
		}
		accounts = append(accounts, ledgerstate.Account{Credential: scriptCred(fill28(0xff))})
		state, err := ledgerstate.NewEpochState{
			CertState:  ledgerstate.CertState{Accounts: accounts},
			Governance: ledgerstate.Governance{CurrentPParams: testPParams()},
		}.Encode()
		require.NoError(t, err)
		raw := at(t, state, 3, 1, 0, 2, 0)
		if count == 23 {
			assert.EqualValues(t, 0xa0|23, raw[0])
			assert.Equal(t, []byte{0x82, 0x01}, []byte(raw[1:3]), "script credential first")
			continue
		}
		assert.EqualValues(t, 0xbf, raw[0])
		assert.EqualValues(t, 0xff, raw[len(raw)-1])
		assert.Equal(t, []byte{0x82, 0x01}, []byte(raw[1:3]), "script credential first")
	}
}

// TestSnapShotCountsSelfDelegatedOwners covers the pool fields derived from
// snapshot stake.
func TestSnapShotCountsSelfDelegatedOwners(t *testing.T) {
	t.Parallel()

	poolID := common.PoolKeyHash(fill28(1))
	owner, other := fill28(2), fill28(3)
	state, err := ledgerstate.NewEpochState{
		CertState: ledgerstate.CertState{Pools: []ledgerstate.Pool{{
			Operator: poolID, Margin: big.NewRat(0, 1), RewardAccount: keyCred(owner),
			Owners: []common.Blake2b224{owner},
		}}},
		SnapShots: ledgerstate.SnapShots{Set: ledgerstate.SnapShot{Stake: []ledgerstate.Stake{
			{Credential: keyCred(owner), Amount: 30, Pool: poolID},
			{Credential: keyCred(other), Amount: 70, Pool: poolID},
		}}},
		Governance: ledgerstate.Governance{CurrentPParams: testPParams()},
	}.Encode()
	require.NoError(t, err)

	pools := byteMap(t, at(t, state, 3, 2, 1, 0, 1))
	record := items(t, pools[cbor.NewByteString(poolID[:])])
	decode := func(raw cbor.RawMessage) (v uint64) {
		_, err := cbor.Decode(raw, &v)
		require.NoError(t, err)
		return v
	}
	require.Len(t, record, 11)
	assert.EqualValues(t, 100, decode(record[0]), "stake")
	require.Greater(t, len(record[2]), 3)
	assert.Len(t, items(t, record[2][3:]), 1, "self-delegated owners")
	assert.EqualValues(t, 30, decode(record[3]), "owner stake")
	assert.EqualValues(t, 2, decode(record[9]), "delegators")
}

func TestEncodeRejectsInconsistentInput(t *testing.T) {
	t.Parallel()

	poolID := common.PoolKeyHash(fill28(1))
	pool := ledgerstate.Pool{Operator: poolID, Margin: big.NewRat(0, 1), RewardAccount: keyCred(fill28(2))}
	account := ledgerstate.Account{Credential: keyCred(fill28(3))}
	for name, tc := range map[string]struct {
		change func(*ledgerstate.NewEpochState)
		want   string
	}{
		"no protocol parameters": {
			func(s *ledgerstate.NewEpochState) { s.Governance.CurrentPParams = nil },
			"current protocol parameters are required",
		},
		"duplicate account": {
			func(s *ledgerstate.NewEpochState) {
				s.CertState.Accounts = []ledgerstate.Account{account, account}
			},
			"duplicate map key",
		},
		"duplicate pool": {
			func(s *ledgerstate.NewEpochState) { s.CertState.Pools = []ledgerstate.Pool{pool, pool} },
			"duplicate pool",
		},
		"unregistered future pool": {
			func(s *ledgerstate.NewEpochState) { s.CertState.FuturePools = []ledgerstate.Pool{pool} },
			"is not registered",
		},
		"unregistered retiring pool": {
			func(s *ledgerstate.NewEpochState) {
				s.CertState.Retiring = map[common.PoolKeyHash]uint64{poolID: 1}
			},
			"is not registered",
		},
		"stake to an unknown pool": {
			func(s *ledgerstate.NewEpochState) {
				s.SnapShots.Go.Stake = []ledgerstate.Stake{{Amount: 1, Pool: poolID}}
			},
			"unknown pool",
		},
		"unknown vote": {
			func(s *ledgerstate.NewEpochState) {
				s.Governance.Proposals = []ledgerstate.Proposal{{
					PoolVotes: map[common.PoolKeyHash]common.Vote{poolID: 3},
				}}
			},
			"unknown vote",
		},
		"deposit overflow": {
			func(s *ledgerstate.NewEpochState) {
				s.CertState.Accounts = []ledgerstate.Account{
					{Credential: keyCred(fill28(4)), Deposit: ^uint64(0)},
					{Credential: keyCred(fill28(5)), Deposit: 1},
				}
			},
			"overflows",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			state := ledgerstate.NewEpochState{
				Governance: ledgerstate.Governance{CurrentPParams: testPParams()},
			}
			tc.change(&state)
			_, err := state.Encode()
			require.ErrorContains(t, err, tc.want)
		})
	}
}
