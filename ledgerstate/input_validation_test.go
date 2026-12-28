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
	"bytes"
	"math/big"
	"testing"

	"github.com/blinklabs-io/gouroboros/ledger/common"
	"github.com/blinklabs-io/ouroboros-mock/ledgerstate"
	"github.com/stretchr/testify/require"
)

func validationState() ledgerstate.NewEpochState {
	return ledgerstate.NewEpochState{
		CertState: ledgerstate.CertState{Pools: []ledgerstate.Pool{{
			Operator: common.PoolKeyHash(fill28(1)), Margin: big.NewRat(1, 10),
			RewardAccount: keyCred(fill28(2)),
		}}},
		Governance: ledgerstate.Governance{
			CurrentPParams: testPParams(),
			Committee:      &ledgerstate.Committee{Threshold: big.NewRat(1, 2)},
		},
	}
}

// TestEncodeChecksUnitIntervals requires margins and the committee threshold
// to lie in [0, 1], as the ledger's UnitInterval decoder does.
func TestEncodeChecksUnitIntervals(t *testing.T) {
	t.Parallel()

	for name, set := range map[string]func(*ledgerstate.NewEpochState, *big.Rat){
		"pool margin": func(s *ledgerstate.NewEpochState, r *big.Rat) {
			s.CertState.Pools[0].Margin = r
		},
		"future pool margin": func(s *ledgerstate.NewEpochState, r *big.Rat) {
			future := s.CertState.Pools[0]
			future.Margin = r
			s.CertState.Pools[0].Margin = big.NewRat(1, 10)
			s.CertState.FuturePools = []ledgerstate.Pool{future}
		},
		"snapshot pool margin": func(s *ledgerstate.NewEpochState, r *big.Rat) {
			snapshot := s.CertState.Pools[0]
			snapshot.Margin = r
			s.SnapShots.Mark.Pools = []ledgerstate.Pool{snapshot}
		},
		"committee threshold": func(s *ledgerstate.NewEpochState, r *big.Rat) {
			s.Governance.Committee.Threshold = r
		},
	} {
		for _, tc := range []struct {
			value *big.Rat
			valid bool
		}{
			{big.NewRat(-1, 100), false},
			{big.NewRat(0, 1), true},
			{big.NewRat(1, 1), true},
			{big.NewRat(101, 100), false},
		} {
			t.Run(name+"/"+tc.value.String(), func(t *testing.T) {
				t.Parallel()
				state := validationState()
				set(&state, tc.value)
				_, err := state.Encode()
				if tc.valid {
					require.NoError(t, err)
					return
				}
				require.ErrorContains(t, err, "must be within [0, 1]")
			})
		}
	}
}

// TestEncodeChecksDRepShape requires the credential of each DRep form to
// match what the ledger decodes: 28 bytes for the key and script forms and
// nothing for the predefined ones.
func TestEncodeChecksDRepShape(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		drep common.Drep
		want string
	}{
		"key hash":                      {common.Drep{Type: common.DrepTypeAddrKeyHash, Credential: bytes.Repeat([]byte{1}, 28)}, ""},
		"script hash":                   {common.Drep{Type: common.DrepTypeScriptHash, Credential: bytes.Repeat([]byte{1}, 28)}, ""},
		"abstain":                       {common.Drep{Type: common.DrepTypeAbstain}, ""},
		"no confidence":                 {common.Drep{Type: common.DrepTypeNoConfidence}, ""},
		"short key hash":                {common.Drep{Type: common.DrepTypeAddrKeyHash, Credential: bytes.Repeat([]byte{1}, 27)}, "28 bytes"},
		"long script hash":              {common.Drep{Type: common.DrepTypeScriptHash, Credential: bytes.Repeat([]byte{1}, 29)}, "28 bytes"},
		"key hash without credential":   {common.Drep{Type: common.DrepTypeAddrKeyHash}, "28 bytes"},
		"abstain with credential":       {common.Drep{Type: common.DrepTypeAbstain, Credential: []byte{1}}, "no credential"},
		"no confidence with credential": {common.Drep{Type: common.DrepTypeNoConfidence, Credential: bytes.Repeat([]byte{1}, 28)}, "no credential"},
		"unknown type":                  {common.Drep{Type: 4}, "unknown drep type"},
	} {
		check := func(t *testing.T, state ledgerstate.NewEpochState) {
			t.Helper()
			_, err := state.Encode()
			if tc.want == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.want)
		}
		t.Run("delegation/"+name, func(t *testing.T) {
			t.Parallel()
			state := validationState()
			drep := tc.drep
			state.CertState.Accounts = []ledgerstate.Account{
				{Credential: keyCred(fill28(3)), DRep: &drep},
			}
			check(t, state)
		})
		t.Run("stake/"+name, func(t *testing.T) {
			t.Parallel()
			state := validationState()
			state.Governance.DRepStake = []ledgerstate.DRepStake{{DRep: tc.drep, Amount: 1}}
			check(t, state)
		})
	}

	t.Run("duplicate predefined", func(t *testing.T) {
		t.Parallel()
		state := validationState()
		state.Governance.DRepStake = []ledgerstate.DRepStake{
			{DRep: common.Drep{Type: common.DrepTypeAbstain, Credential: []byte{1}}, Amount: 1},
			{DRep: common.Drep{Type: common.DrepTypeAbstain, Credential: []byte{2}}, Amount: 1},
		}
		_, err := state.Encode()
		require.Error(t, err)
	})
}

// TestEncodeChecksFuturePoolRewardAccount applies to a staged re-registration
// the credential check a registered pool already gets.
func TestEncodeChecksFuturePoolRewardAccount(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		credType uint
		valid    bool
	}{
		{common.CredentialTypeAddrKeyHash, true},
		{common.CredentialTypeScriptHash, true},
		{42, false},
	} {
		state := validationState()
		future := state.CertState.Pools[0]
		future.RewardAccount.CredType = tc.credType
		state.CertState.FuturePools = []ledgerstate.Pool{future}
		_, err := state.Encode()
		if tc.valid {
			require.NoError(t, err, "type %d", tc.credType)
			continue
		}
		require.ErrorContains(t, err, "unknown credential type", "type %d", tc.credType)
	}
}
