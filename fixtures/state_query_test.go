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
	"bytes"
	"encoding/hex"
	"encoding/json"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/blinklabs-io/gouroboros/cbor"
	"github.com/blinklabs-io/gouroboros/ledger"
	"github.com/blinklabs-io/gouroboros/ledger/dijkstra"
	"github.com/blinklabs-io/gouroboros/protocol/localstatequery"
	"github.com/blinklabs-io/ouroboros-mock/fixtures"
	"github.com/stretchr/testify/require"
)

const dijkstraStateQueryRoot = "cardano-ledger/libs/cardano-ledger-api/" +
	"golden/dijkstra/"

// stateQuerySamples returns the golden's samples: upstream writes each golden
// as one array holding several results of the same query.
func stateQuerySamples(
	t *testing.T,
	harness *fixtures.Harness,
	relPath string,
) []cbor.RawMessage {
	t.Helper()
	fixture, err := harness.Fixture(relPath)
	require.NoError(t, err)
	require.Equal(t, fixtures.KindStateQueryResult, fixture.Kind)
	data, err := fixture.Read()
	require.NoError(t, err)
	var samples []cbor.RawMessage
	_, err = cbor.Decode(data, &samples)
	require.NoError(t, err)
	require.NotEmpty(t, samples)
	return samples
}

func stateQueryJSONSamples(
	t *testing.T,
	harness *fixtures.Harness,
	relPath string,
) []json.RawMessage {
	t.Helper()
	fixture, err := harness.Fixture(relPath)
	require.NoError(t, err)
	require.Equal(t, fixtures.KindStateQueryResult, fixture.Kind)
	data, err := fixture.Read()
	require.NoError(t, err)
	samples := []json.RawMessage{}
	require.NoError(t, json.Unmarshal(data, &samples))
	return samples
}

func TestDijkstraStateQueryGoldensExecute(t *testing.T) {
	t.Parallel()
	harness := fixtures.NewHarness(fixtures.HarnessConfig{})
	collected, err := harness.Collect()
	require.NoError(t, err)

	cborCount := 0
	jsonCount := 0
	for _, fixture := range collected {
		if !strings.HasPrefix(fixture.RelPath, dijkstraStateQueryRoot) {
			continue
		}
		require.Equal(t, fixtures.KindStateQueryResult, fixture.Kind, fixture.RelPath)
		require.Equal(t, "dijkstra", fixture.Era, fixture.RelPath)
		result, err := harness.ExecuteFixture(fixture.RelPath)
		require.NoError(t, err)
		require.NoError(t, result.Error, fixture.RelPath)
		require.True(t, result.Success, fixture.RelPath)
		require.Greater(t, result.CaseCount, 0, fixture.RelPath)
		switch fixture.Format {
		case fixtures.FormatCBOR:
			cborCount++
		case fixtures.FormatJSON:
			jsonCount++
		default:
			t.Fatalf("unexpected format %q for %s", fixture.Format, fixture.RelPath)
		}
	}
	require.Equal(t, 26, cborCount)
	require.Equal(t, cborCount, jsonCount)
}

func TestDijkstraLeiosCommitteeGoldenMatchesJSON(t *testing.T) {
	t.Parallel()
	harness := fixtures.NewHarness(fixtures.HarnessConfig{})
	cborSamples := stateQuerySamples(
		t, harness, dijkstraStateQueryRoot+"cbor/queryLeiosCommittee.cbor",
	)
	jsonSamples := stateQueryJSONSamples(
		t, harness, dijkstraStateQueryRoot+"json/queryLeiosCommittee.json",
	)
	require.Len(t, cborSamples, 3)
	require.Len(t, jsonSamples, len(cborSamples))

	type jsonSeat struct {
		PoolID string  `json:"poolId"`
		VKey   *string `json:"vKey"`
		Weight struct {
			Numerator   int64 `json:"numerator"`
			Denominator int64 `json:"denominator"`
		} `json:"weight"`
	}
	type jsonCommittee struct {
		Current []jsonSeat  `json:"currentLeiosCommittee"`
		Future  *[]jsonSeat `json:"futureLeiosCommittee"`
	}
	requireSeats := func(
		t *testing.T,
		want []jsonSeat,
		got []localstatequery.LeiosCommitteeSeat,
	) {
		t.Helper()
		require.Len(t, got, len(want))
		for i, seat := range want {
			require.Equal(t, seat.PoolID, hex.EncodeToString(got[i].PoolId[:]))
			require.Zero(t, got[i].Weight.Cmp(big.NewRat(
				seat.Weight.Numerator, seat.Weight.Denominator,
			)))
			if seat.VKey == nil {
				require.Nil(t, got[i].VKey)
				continue
			}
			require.Equal(t, *seat.VKey, hex.EncodeToString(got[i].VKey))
		}
	}

	sawPoolSeat := false
	for i := range cborSamples {
		// The golden holds the bare result; the decoder reads it inside the
		// single-element result array of the node-to-client reply.
		wrapped, err := cbor.Encode([]any{cborSamples[i]})
		require.NoError(t, err)
		var result localstatequery.LeiosCommitteeResult
		_, err = cbor.Decode(wrapped, &result)
		require.NoError(t, err)

		var want jsonCommittee
		require.NoError(t, json.Unmarshal(jsonSamples[i], &want))
		requireSeats(t, want.Current, result.Current)
		if want.Future == nil {
			require.Nil(t, result.Next)
		} else {
			require.NotNil(t, result.Next)
			requireSeats(t, *want.Future, result.Next)
		}
		sawPoolSeat = sawPoolSeat || len(result.Current) > 0
	}
	require.True(t, sawPoolSeat)
}

func TestDijkstraStateQueryScalarGoldens(t *testing.T) {
	t.Parallel()
	harness := fixtures.NewHarness(fixtures.HarnessConfig{})

	epochs := stateQuerySamples(
		t, harness, dijkstraStateQueryRoot+"cbor/queryCurrentEpochNo.cbor",
	)
	var gotEpochs []uint64
	for _, sample := range epochs {
		var epoch uint64
		_, err := cbor.Decode(sample, &epoch)
		require.NoError(t, err)
		gotEpochs = append(gotEpochs, epoch)
	}
	require.Equal(t, []uint64{0, 500, math.MaxUint64}, gotEpochs)

	votes := stateQuerySamples(
		t, harness, dijkstraStateQueryRoot+"cbor/queryStakePoolDefaultVote.cbor",
	)
	wantVotes := []string{}
	require.NoError(t, json.Unmarshal(
		[]byte(mustReadFixture(
			t, harness, dijkstraStateQueryRoot+"json/queryStakePoolDefaultVote.json",
		)),
		&wantVotes,
	))
	require.Len(t, votes, len(wantVotes))
	for i, sample := range votes {
		var tag uint
		_, err := cbor.Decode(sample, &tag)
		require.NoError(t, err)
		require.Equal(t, []string{
			"DefaultNo", "DefaultAbstain", "DefaultNoConfidence",
		}[tag], wantVotes[i])
	}

	hashes := stateQuerySamples(
		t, harness, dijkstraStateQueryRoot+"cbor/queryConstitutionHash.cbor",
	)
	wantHashes := []string{}
	require.NoError(t, json.Unmarshal(
		[]byte(mustReadFixture(
			t, harness, dijkstraStateQueryRoot+"json/queryConstitutionHash.json",
		)),
		&wantHashes,
	))
	require.Len(t, hashes, len(wantHashes))
	for i, sample := range hashes {
		var hash ledger.Blake2b256
		_, err := cbor.Decode(sample, &hash)
		require.NoError(t, err)
		require.Equal(t, wantHashes[i], hex.EncodeToString(hash[:]))
	}
}

func mustReadFixture(
	t *testing.T,
	harness *fixtures.Harness,
	relPath string,
) string {
	t.Helper()
	fixture, err := harness.Fixture(relPath)
	require.NoError(t, err)
	data, err := fixture.Read()
	require.NoError(t, err)
	return string(data)
}

func TestDijkstraProtocolParametersQueryGoldens(t *testing.T) {
	t.Parallel()
	harness := fixtures.NewHarness(fixtures.HarnessConfig{})

	// Samples differ: some carry no cost models, so the JSON golden gives
	// each sample's expected PlutusV4 cost model length.
	type jsonParams struct {
		CostModels map[string][]int64 `json:"costModels"`
		Leios      uint16             `json:"leiosCommitteeSize"`
		Version    struct {
			Major uint `json:"major"`
		} `json:"protocolVersion"`
	}
	check := func(
		t *testing.T,
		raw cbor.RawMessage,
		want json.RawMessage,
	) bool {
		t.Helper()
		var wantParams jsonParams
		require.NoError(t, json.Unmarshal(want, &wantParams))
		var params dijkstra.DijkstraProtocolParameters
		_, err := cbor.Decode(raw, &params)
		require.NoError(t, err)
		require.Equal(t, wantParams.Version.Major, params.ProtocolVersion.Major)
		require.Equal(t, wantParams.Leios, params.LeiosCommitteeSize)
		require.Equal(t, wantParams.CostModels["PlutusV4"], params.CostModels[3])
		return len(params.CostModels[3]) == 369
	}

	current := stateQuerySamples(
		t, harness, dijkstraStateQueryRoot+"cbor/queryCurrentPParams.cbor",
	)
	currentJSON := stateQueryJSONSamples(
		t, harness, dijkstraStateQueryRoot+"json/queryCurrentPParams.json",
	)
	require.Len(t, currentJSON, len(current))
	sawV4 := false
	for i, sample := range current {
		sawV4 = check(t, sample, currentJSON[i]) || sawV4
	}
	require.True(t, sawV4)

	// A future-parameters result is an optional value: [] is none and [x] is
	// the proposed parameters.
	future := stateQuerySamples(
		t, harness, dijkstraStateQueryRoot+"cbor/queryFuturePParams.cbor",
	)
	futureJSON := stateQueryJSONSamples(
		t, harness, dijkstraStateQueryRoot+"json/queryFuturePParams.json",
	)
	require.Len(t, futureJSON, len(future))
	sawProposed := false
	for i, sample := range future {
		var maybe []cbor.RawMessage
		_, err := cbor.Decode(sample, &maybe)
		require.NoError(t, err)
		if len(maybe) == 0 {
			require.Equal(t, "null", string(bytes.TrimSpace(futureJSON[i])))
			continue
		}
		require.Len(t, maybe, 1)
		check(t, maybe[0], futureJSON[i])
		sawProposed = true
	}
	require.True(t, sawProposed)
}

func TestDijkstraGenesisGoldenDecodes(t *testing.T) {
	t.Parallel()
	harness := fixtures.NewHarness(fixtures.HarnessConfig{})
	const relPath = "cardano-ledger/eras/dijkstra/impl/golden/dijkstra-genesis.json"
	fixture, err := harness.Fixture(relPath)
	require.NoError(t, err)
	require.Equal(t, fixtures.KindGenesis, fixture.Kind)
	data, err := fixture.Read()
	require.NoError(t, err)
	genesis, err := dijkstra.NewDijkstraGenesisFromReader(bytes.NewReader(data))
	require.NoError(t, err)
	require.Len(t, genesis.PlutusV4CostModel, 369)
	require.Equal(t, uint16(900), genesis.LeiosCommitteeSize)
	require.Equal(t, uint32(1000), genesis.LeiosAnnouncementPeriodLength)
	harness.RunExecution(t, relPath)
}

func TestAlonzoNodeIssue4228BlockGoldenDecodes(t *testing.T) {
	t.Parallel()
	harness := fixtures.NewHarness(fixtures.HarnessConfig{})
	const relPath = "cardano-ledger/eras/alonzo/test-suite/golden/" +
		"block-node-issue-4228.cbor"
	fixture, err := harness.Fixture(relPath)
	require.NoError(t, err)
	require.Equal(t, fixtures.KindBlock, fixture.Kind)
	require.Equal(t, fixtures.FormatCBOR, fixture.Format)
	block, err := fixture.DecodeLedgerBlock()
	require.NoError(t, err)
	require.Equal(t, int(ledger.BlockTypeAlonzo), block.Type())
}

// queryStakePoolState samples are checked against the gouroboros stake pool
// state record, so a pool whose record is not a valid entry is rejected.
func TestDijkstraStakePoolStateGoldenRejectsMalformedPoolRecord(t *testing.T) {
	t.Parallel()
	cborRel := dijkstraStateQueryRoot + "cbor/queryStakePoolState.cbor"
	jsonRel := dijkstraStateQueryRoot + "json/queryStakePoolState.json"
	upstream := fixtures.NewHarness(fixtures.HarnessConfig{})
	samples := stateQuerySamples(t, upstream, cborRel)
	// The first sample is the empty map; a later one registers pools.
	var poolID ledger.Blake2b224
	found := false
	for _, sample := range samples {
		var pools map[ledger.Blake2b224]cbor.RawMessage
		_, err := cbor.Decode([]byte(sample), &pools)
		require.NoError(t, err)
		for id := range pools {
			poolID, found = id, true
			break
		}
		if found {
			break
		}
	}
	require.True(t, found, "no golden sample registers a pool")

	for name, record := range map[string]any{
		"integer record":     0,
		"empty array record": []any{},
		"short array record": []any{0, 1, 2},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			bad, err := cbor.Encode([]any{
				map[ledger.Blake2b224]any{poolID: record},
			})
			require.NoError(t, err)

			// The JSON golden must pair with the CBOR one, one sample each.
			root := t.TempDir()
			for rel, data := range map[string][]byte{
				cborRel:        bad,
				jsonRel:        []byte("[{}]"),
				"manifest.txt": []byte("./" + cborRel + "\n./" + jsonRel + "\n"),
			} {
				dst := filepath.Join(root, filepath.FromSlash(rel))
				require.NoError(t, os.MkdirAll(filepath.Dir(dst), 0o755))
				require.NoError(t, os.WriteFile(dst, data, 0o644))
			}
			harness := fixtures.NewHarness(
				fixtures.HarnessConfig{FixturesRoot: root},
			)
			result, err := harness.ExecuteFixture(cborRel)
			require.NoError(t, err)
			require.Error(t, result.Error)
			require.False(t, result.Success)
		})
	}
}
