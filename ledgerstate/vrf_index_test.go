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

// TestVrfKeyIndexCountsFutureKeys follows populateVRFKeyHashes: a pool holds
// one reference through its active VRF key and one more through its future
// parameters when those carry a different key.
func TestVrfKeyIndexCountsFutureKeys(t *testing.T) {
	t.Parallel()

	poolID := common.PoolKeyHash(fill28(1))
	oldVrf, newVrf := fill32(0x0a), fill32(0x0b)
	pool := func(vrf common.Blake2b256) ledgerstate.Pool {
		return ledgerstate.Pool{
			Operator: poolID, VrfKeyHash: vrf, Margin: big.NewRat(0, 1),
			RewardAccount: keyCred(fill28(2)),
		}
	}
	for name, tc := range map[string]struct {
		future []ledgerstate.Pool
		want   map[common.Blake2b256]uint64
	}{
		"no re-registration": {
			nil,
			map[common.Blake2b256]uint64{oldVrf: 1},
		},
		"re-registration with the same key": {
			[]ledgerstate.Pool{pool(oldVrf)},
			map[common.Blake2b256]uint64{oldVrf: 1},
		},
		"re-registration with a new key": {
			[]ledgerstate.Pool{pool(newVrf)},
			map[common.Blake2b256]uint64{oldVrf: 1, newVrf: 1},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			state, err := ledgerstate.NewEpochState{
				CertState: ledgerstate.CertState{
					Pools:       []ledgerstate.Pool{pool(oldVrf)},
					FuturePools: tc.future,
				},
				Governance: ledgerstate.Governance{CurrentPParams: testPParams()},
			}.Encode()
			require.NoError(t, err)

			got := map[cbor.ByteString]uint64{}
			_, err = cbor.Decode(at(t, state, 3, 1, 0, 1, 0), &got)
			require.NoError(t, err)
			want := map[cbor.ByteString]uint64{}
			for vrf, count := range tc.want {
				want[cbor.NewByteString(vrf[:])] = count
			}
			assert.Equal(t, want, got)
		})
	}
}
