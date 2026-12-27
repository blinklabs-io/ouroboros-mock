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
	"os"
	"path/filepath"
	"testing"

	"github.com/blinklabs-io/gouroboros/cbor"
	"github.com/blinklabs-io/ouroboros-mock/fixtures"
	"github.com/stretchr/testify/require"
)

// Upstream decodes Alonzo through Conway translation cases as exactly six
// fields; only the Dijkstra golden still carries the five-field form.
func TestTranslationCaseWidthFollowsEra(t *testing.T) {
	t.Parallel()
	conwayRel := "cardano-ledger/eras/conway/impl/golden/translations.cbor"
	dijkstraRel := "cardano-ledger/eras/dijkstra/impl/golden/translations.cbor"
	read := func(rel string) []byte {
		data, err := os.ReadFile(filepath.Join("upstream", rel))
		require.NoError(t, err)
		return data
	}
	// dropPurpose rewrites every six-field case without its Plutus purpose.
	dropPurpose := func(data []byte) []byte {
		var cases []cbor.RawMessage
		_, err := cbor.Decode(data, &cases)
		require.NoError(t, err)
		out := make([]any, 0, len(cases))
		for _, rawCase := range cases {
			var items []cbor.RawMessage
			_, err := cbor.Decode(rawCase, &items)
			require.NoError(t, err)
			require.Len(t, items, 6)
			out = append(out, []cbor.RawMessage{
				items[0], items[1], items[2], items[3], items[5],
			})
		}
		encoded, err := cbor.Encode(out)
		require.NoError(t, err)
		return encoded
	}
	for _, tc := range []struct {
		name  string
		rel   string
		data  []byte
		valid bool
	}{
		{"conway_six_field", conwayRel, read(conwayRel), true},
		{"conway_five_field", conwayRel, dropPurpose(read(conwayRel)), false},
		{"dijkstra_five_field", dijkstraRel, read(dijkstraRel), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			path := filepath.Join(root, tc.rel)
			require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
			require.NoError(t, os.WriteFile(path, tc.data, 0o600))
			require.NoError(t, os.WriteFile(
				filepath.Join(root, "manifest.txt"), []byte(tc.rel+"\n"), 0o600,
			))
			harness := fixtures.NewHarness(
				fixtures.HarnessConfig{FixturesRoot: root},
			)
			result, err := harness.ExecuteFixture(tc.rel)
			require.NoError(t, err)
			require.Equal(t, tc.valid, result.Success, "%v", result.Error)
		})
	}
}
