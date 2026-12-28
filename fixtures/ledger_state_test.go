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

package fixtures_test

import (
	"math/big"
	"reflect"
	"testing"

	"github.com/blinklabs-io/gouroboros/cbor"
	"github.com/blinklabs-io/ouroboros-mock/conformance"
	"github.com/blinklabs-io/ouroboros-mock/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestConwayLedgerStateFixture requires the committed snapshot to match its
// typed inputs and to parse.
func TestConwayLedgerStateFixture(t *testing.T) {
	t.Parallel()

	want, err := fixtures.ConwayLedgerState().Encode()
	require.NoError(t, err)
	require.Equal(t, want, fixtures.ConwayLedgerStateCBOR(), "run go generate ./fixtures")

	parsed, err := conformance.ParseInitialState(fixtures.ConwayLedgerStateCBOR())
	require.NoError(t, err)
	assert.EqualValues(t, 100, parsed.CurrentEpoch)
	assert.Len(t, parsed.Utxos, 2)
	assert.Len(t, parsed.StakeRegistrationsByCredential, 2)
	assert.Len(t, parsed.PoolRegistrations, 1)
	assert.Len(t, parsed.DRepRegistrations, 1)
	assert.Len(t, parsed.Proposals, 1)
}

// TestConwayLedgerStateIsIndependentPerCall requires each snapshot and each
// voting threshold to own its storage, so a caller can change one of them
// without changing the others.
func TestConwayLedgerStateIsIndependentPerCall(t *testing.T) {
	t.Parallel()

	state := fixtures.ConwayLedgerState()
	snapshots := state.SnapShots
	require.NotEmpty(t, snapshots.Mark.Stake)
	snapshots.Mark.Stake[0].Amount++
	assert.NotEqual(t, snapshots.Mark.Stake[0].Amount, snapshots.Set.Stake[0].Amount, "set")
	assert.NotEqual(t, snapshots.Mark.Stake[0].Amount, snapshots.Go.Stake[0].Amount, "go")

	params := state.Governance.CurrentPParams
	seen := map[*big.Rat]string{}
	for _, group := range []reflect.Value{
		reflect.ValueOf(params.PoolVotingThresholds),
		reflect.ValueOf(params.DRepVotingThresholds),
	} {
		for i := range group.NumField() {
			rat, ok := group.Field(i).Interface().(cbor.Rat)
			if !ok {
				continue
			}
			require.NotNil(t, rat.Rat)
			name := group.Type().Name() + "." + group.Type().Field(i).Name
			if other, dup := seen[rat.Rat]; dup {
				assert.Failf(t, "shared threshold", "%s shares a value with %s", name, other)
			}
			seen[rat.Rat] = name
		}
	}
	assert.Len(t, seen, 15)
}
