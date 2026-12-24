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

package fixtures

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/blinklabs-io/gouroboros/cbor"
	lcommon "github.com/blinklabs-io/gouroboros/ledger/common"
	"github.com/blinklabs-io/gouroboros/ledger/dijkstra"
	"github.com/blinklabs-io/gouroboros/protocol/localstatequery"
)

const ledgerAPIGoldenRoot = "cardano-ledger/libs/cardano-ledger-api/golden/"

// stateQueryDecoder decodes one sample of a state-query golden.
type stateQueryDecoder func(sample cbor.RawMessage) error

// decodeStateQuery decodes a sample into T. The goldens hold the bare ledger
// result; some gouroboros decoders read it inside the single-element result
// array of the node-to-client reply, which wrapped selects.
func decodeStateQuery[T any](wrapped bool) stateQueryDecoder {
	return func(sample cbor.RawMessage) error {
		data := []byte(sample)
		if wrapped {
			var err error
			if data, err = cbor.Encode([]any{sample}); err != nil {
				return err
			}
		}
		var value T
		_, err := cbor.Decode(data, &value)
		return err
	}
}

// stateQueryDRepKey is a comparable map key decoded from a DRep.
type stateQueryDRepKey string

func (k *stateQueryDRepKey) UnmarshalCBOR(data []byte) error {
	var drep lcommon.Drep
	if _, err := cbor.Decode(data, &drep); err != nil {
		return err
	}
	*k = stateQueryDRepKey(fmt.Sprintf("%d/%x", drep.Type, drep.Credential))
	return nil
}

type stateQueryPoolRelays struct {
	cbor.StructAsArray
	Stake  cbor.Rat
	Relays []lcommon.PoolRelay
}

// decodeFuturePParams reads the optional future protocol parameters: [] is
// none and [x] holds the proposed parameters.
func decodeFuturePParams(sample cbor.RawMessage) error {
	var maybe []cbor.RawMessage
	if _, err := cbor.Decode([]byte(sample), &maybe); err != nil {
		return err
	}
	switch len(maybe) {
	case 0:
		return nil
	case 1:
		var params dijkstra.DijkstraProtocolParameters
		_, err := cbor.Decode([]byte(maybe[0]), &params)
		return err
	default:
		return fmt.Errorf("optional value holds %d items", len(maybe))
	}
}

// stateQueryDecoders maps each Dijkstra state-query golden to the gouroboros
// types that decode it. A golden with no entry fails execution.
var stateQueryDecoders = map[string]stateQueryDecoder{
	"queryAccountsDeposits":          decodeStateQuery[localstatequery.StakeDelegDepositsResult](true),
	"queryChainAccountState":         decodeStateQuery[localstatequery.AccountStateResult](true),
	"queryCommitteeMembersState":     decodeStateQuery[localstatequery.CommitteeMembersStateResult](false),
	"queryConstitution":              decodeStateQuery[localstatequery.ConstitutionResult](false),
	"queryConstitutionHash":          decodeStateQuery[lcommon.Blake2b256](false),
	"queryCurrentEpochNo":            decodeStateQuery[uint64](false),
	"queryCurrentPParams":            decodeStateQuery[dijkstra.DijkstraProtocolParameters](false),
	"queryDRepDelegatees":            decodeStateQuery[localstatequery.FilteredVoteDelegateesResult](true),
	"queryDRepDelegations":           decodeStateQuery[map[stateQueryDRepKey]cbor.SetType[localstatequery.StakeCredential]](false),
	"queryDRepStakeDistr":            decodeStateQuery[localstatequery.DRepStakeDistrResult](true),
	"queryDRepState":                 decodeStateQuery[localstatequery.DRepStateResult](false),
	"queryFuturePParams":             decodeFuturePParams,
	"queryGovState":                  decodeStateQuery[localstatequery.GovStateResult](false),
	"queryLeiosCommittee":            decodeStateQuery[localstatequery.LeiosCommitteeResult](true),
	"queryPoolParameters":            decodeStateQuery[localstatequery.StakePoolParamsResult](true),
	"queryPoolState":                 decodeStateQuery[localstatequery.PoolStateResult](false),
	"queryProposals":                 decodeStateQuery[localstatequery.ProposalsResult](true),
	"queryRatifyState":               decodeStateQuery[localstatequery.RatifyStateResult](false),
	"queryRegisteredDRepStakeDistr":  decodeStateQuery[map[localstatequery.StakeCredential]uint64](false),
	"querySPOStakeDistr":             decodeStateQuery[localstatequery.SPOStakeDistrResult](true),
	"querySetSnapshotStakePoolDistr": decodeStateQuery[localstatequery.PoolDistribution](false),
	"queryStakePoolDefaultVote":      decodeStateQuery[uint](false),
	"queryStakePoolDelegsAndRewards": decodeStateQuery[localstatequery.FilteredDelegationsAndRewardAccountsResult](true),
	"queryStakePoolRelays":           decodeStateQuery[map[lcommon.Blake2b224]stateQueryPoolRelays](false),
	// gouroboros has no stake-pool-state result type; check the pool-keyed map.
	"queryStakePoolState": decodeStateQuery[map[lcommon.Blake2b224]cbor.RawMessage](false),
	"queryStakeSnapshots": decodeStateQuery[localstatequery.StakeSnapshotsResult](false),
}

func executeStateQueryResultFixture(
	fixture Fixture,
	fixtureMap map[string]Fixture,
) (int, error) {
	data, err := fixture.Read()
	if err != nil {
		return 0, err
	}
	name := strings.TrimSuffix(fixture.Name, "."+string(fixture.Format))

	if fixture.Format == FormatCBOR {
		decode, ok := stateQueryDecoders[name]
		if !ok {
			return 0, fmt.Errorf("no decoder for state-query golden %s", fixture.RelPath)
		}
		var samples []cbor.RawMessage
		if _, err := cbor.Decode(data, &samples); err != nil {
			return 0, fmt.Errorf("failed to decode samples of %s: %w", fixture.RelPath, err)
		}
		if len(samples) == 0 {
			return 0, fmt.Errorf("state-query golden has no samples: %s", fixture.RelPath)
		}
		for i, sample := range samples {
			if err := decode(sample); err != nil {
				return 0, fmt.Errorf("sample %d of %s: %w", i, fixture.RelPath, err)
			}
		}
		return len(samples), nil
	}
	if fixture.Format == FormatJSON {
		var samples []json.RawMessage
		if err := json.Unmarshal(data, &samples); err != nil {
			return 0, fmt.Errorf("failed to decode samples of %s: %w", fixture.RelPath, err)
		}
		if len(samples) == 0 {
			return 0, fmt.Errorf("state-query golden has no samples: %s", fixture.RelPath)
		}
		sibling, ok := fixtureMap[strings.Replace(
			strings.TrimSuffix(fixture.RelPath, ".json")+".cbor",
			"/json/", "/cbor/", 1,
		)]
		if !ok {
			return 0, fmt.Errorf("no CBOR golden pairs with %s", fixture.RelPath)
		}
		siblingData, err := sibling.Read()
		if err != nil {
			return 0, err
		}
		var siblingSamples []cbor.RawMessage
		if _, err := cbor.Decode(siblingData, &siblingSamples); err != nil {
			return 0, err
		}
		if len(siblingSamples) != len(samples) {
			return 0, fmt.Errorf(
				"%s holds %d samples, its CBOR golden %d",
				fixture.RelPath, len(samples), len(siblingSamples),
			)
		}
		return len(samples), nil
	}
	return 0, fmt.Errorf(
		"unsupported state-query format %q: %s", fixture.Format, fixture.RelPath,
	)
}
