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
	"testing"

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
