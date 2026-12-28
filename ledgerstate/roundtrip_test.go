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
	"encoding/hex"
	"fmt"
	"math/big"
	"os"
	"testing"

	"github.com/blinklabs-io/gouroboros/cbor"
	"github.com/blinklabs-io/gouroboros/ledger"
	"github.com/blinklabs-io/gouroboros/ledger/common"
	"github.com/blinklabs-io/gouroboros/ledger/conway"
	"github.com/blinklabs-io/gouroboros/protocol/localstatequery"
	"github.com/blinklabs-io/ouroboros-mock/conformance"
	mockledger "github.com/blinklabs-io/ouroboros-mock/ledger"
	"github.com/blinklabs-io/ouroboros-mock/ledgerstate"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func fill28(b byte) (ret common.Blake2b224) {
	for i := range ret {
		ret[i] = b
	}
	return ret
}

func fill32(b byte) (ret common.Blake2b256) {
	for i := range ret {
		ret[i] = b
	}
	return ret
}

func testPParams() *conway.ConwayProtocolParameters {
	rat := func() *cbor.Rat { return &cbor.Rat{Rat: big.NewRat(1, 2)} }
	threshold := *rat()
	return &conway.ConwayProtocolParameters{
		A0:              rat(),
		Rho:             rat(),
		Tau:             rat(),
		ProtocolVersion: common.ProtocolParametersProtocolVersion{Major: 11},
		CostModels:      map[uint][]int64{2: {1, 2, 3}},
		ExecutionCosts:  common.ExUnitPrice{MemPrice: rat(), StepPrice: rat()},
		PoolVotingThresholds: conway.PoolVotingThresholds{
			MotionNoConfidence: threshold, CommitteeNormal: threshold,
			CommitteeNoConfidence: threshold, HardForkInitiation: threshold,
			PpSecurityGroup: threshold,
		},
		DRepVotingThresholds: conway.DRepVotingThresholds{
			MotionNoConfidence: threshold, CommitteeNormal: threshold,
			CommitteeNoConfidence: threshold, UpdateToConstitution: threshold,
			HardForkInitiation: threshold, PpNetworkGroup: threshold,
			PpEconomicGroup: threshold, PpTechnicalGroup: threshold,
			PpGovGroup: threshold, TreasuryWithdrawal: threshold,
		},
		MinFeeRefScriptCostPerByte: rat(),
	}
}

func key(c common.Credential) mockledger.RewardAccountKey {
	return mockledger.NewRewardAccountKey(c)
}

// TestEncodeRoundTripsThroughParsers builds a state that uses every input and
// reads it back with the conformance parser and gouroboros.
func TestEncodeRoundTripsThroughParsers(t *testing.T) {
	t.Parallel()

	poolID := common.PoolKeyHash(fill28(0x11))
	retiringID := common.PoolKeyHash(fill28(0x12))
	alice, bob := keyCred(fill28(0x21)), scriptCred(fill28(0x22))
	drepKey, drepScript := keyCred(fill28(0x31)), scriptCred(fill28(0x32))
	cold, resigned := keyCred(fill28(0x41)), scriptCred(fill28(0x42))
	hot := scriptCred(fill28(0x43))
	pool := ledgerstate.Pool{
		Operator: poolID, VrfKeyHash: fill32(0x51), Pledge: 7, Cost: 8,
		Margin: big.NewRat(1, 4), RewardAccount: alice,
		Owners: []common.Blake2b224{alice.Credential}, Deposit: 500,
		Metadata: &common.PoolMetadata{Url: "https://pool", Hash: common.PoolMetadataHash(fill32(0x52).Bytes())},
	}
	retiring := pool
	retiring.Operator, retiring.VrfKeyHash, retiring.Metadata = retiringID, fill32(0x53), nil
	future := pool
	future.Cost = 9

	address := baseAddress(t, fill28(0x61), alice.Credential)
	scriptStake, err := common.NewAddressFromParts(
		common.AddressTypeScriptScript, common.AddressNetworkTestnet,
		fill28(0x62).Bytes(), bob.Credential.Bytes(),
	)
	require.NoError(t, err)
	enterprise, err := common.NewAddressFromParts(
		common.AddressTypeKeyNone, common.AddressNetworkTestnet,
		fill28(0x63).Bytes(), nil,
	)
	require.NoError(t, err)
	datum := common.Blake2b256{}
	for i := range datum {
		datum[i] = byte(i)
	}
	utxos := []ledgerstate.UTxO{
		{TxId: fill32(0x71), Index: 258, Address: address, Amount: 10},
		{TxId: fill32(0x72), Index: 1, Address: scriptStake, Amount: 1 << 40, DatumHash: &datum},
		{TxId: fill32(0x73), Index: 2, Address: enterprise, Amount: 30},
		{TxId: fill32(0x74), Index: 3, Address: enterprise, Amount: 40, DatumHash: &datum},
	}

	rewardAccount, err := common.NewAddressFromBytes(
		append([]byte{0xe0}, alice.Credential.Bytes()...),
	)
	require.NoError(t, err)
	info := conway.ConwayProposalProcedure{
		PPDeposit:       100,
		PPRewardAccount: rewardAccount,
		PPGovAction: conway.ConwayGovAction{
			Type:   uint(common.GovActionTypeInfo),
			Action: &common.InfoGovAction{Type: uint(common.GovActionTypeInfo)},
		},
		PPAnchor: common.GovAnchor{Url: "https://proposal", DataHash: fill32(0x81)},
	}
	root := common.GovActionId{TransactionId: fill32(0x82), GovActionIdx: 1}
	proposal := ledgerstate.Proposal{
		Id:             common.GovActionId{TransactionId: fill32(0x83), GovActionIdx: 2},
		CommitteeVotes: []ledgerstate.Vote{{Voter: hot, Vote: common.Vote(common.GovVoteYes)}},
		DRepVotes:      []ledgerstate.Vote{{Voter: drepScript, Vote: common.Vote(common.GovVoteAbstain)}},
		PoolVotes:      map[common.PoolKeyHash]common.Vote{poolID: common.Vote(common.GovVoteNo)},
		Procedure:      info,
		ProposedIn:     20,
		ExpiresAfter:   26,
	}
	abstain := common.Drep{Type: common.DrepTypeAbstain}
	state := ledgerstate.NewEpochState{
		Epoch:              21,
		BlocksMadePrevious: map[common.PoolKeyHash]uint64{poolID: 3},
		BlocksMadeCurrent:  map[common.PoolKeyHash]uint64{poolID: 4},
		Treasury:           1234,
		Reserves:           5678,
		CertState: ledgerstate.CertState{
			Accounts: []ledgerstate.Account{
				{Credential: alice, Rewards: 5, Deposit: 2, Pool: &poolID, DRep: &common.Drep{
					Type: common.DrepTypeAddrKeyHash, Credential: drepKey.Credential.Bytes(),
				}},
				{Credential: bob, Rewards: 6, Deposit: 3, DRep: &abstain},
			},
			Pools:       []ledgerstate.Pool{pool, retiring},
			FuturePools: []ledgerstate.Pool{future},
			Retiring:    map[common.PoolKeyHash]uint64{retiringID: 30},
			DReps: []ledgerstate.DRep{
				{Credential: drepKey, Expiry: 40, Deposit: 500, Anchor: &common.GovAnchor{Url: "https://drep", DataHash: fill32(0x91)}},
				{Credential: drepScript, Expiry: 41, Deposit: 600},
			},
			Committee: []ledgerstate.CommitteeAuthorization{
				{Cold: cold, Hot: &hot},
				{Cold: resigned},
			},
			DormantEpochs: 2,
		},
		UTxOs: utxos,
		Fees:  11,
		Governance: ledgerstate.Governance{
			Proposals: []ledgerstate.Proposal{proposal},
			Roots:     ledgerstate.ProposalRoots{HardFork: &root},
			Committee: &ledgerstate.Committee{
				Members:   []ledgerstate.CommitteeMember{{Cold: cold, Expiry: 50}, {Cold: resigned, Expiry: 51}},
				Threshold: big.NewRat(3, 5),
			},
			Constitution: ledgerstate.Constitution{
				Anchor:     common.GovAnchor{Url: "https://constitution", DataHash: fill32(0xa1)},
				ScriptHash: fill28(0xa2).Bytes(),
			},
			CurrentPParams: testPParams(),
			DRepStake:      []ledgerstate.DRepStake{{DRep: abstain, Amount: 6}},
			Enacted:        []ledgerstate.Proposal{proposal},
			Expired:        []common.GovActionId{root},
		},
		SnapShots: ledgerstate.SnapShots{
			Mark: ledgerstate.SnapShot{Stake: []ledgerstate.Stake{{Credential: alice, Amount: 15, Pool: poolID}}},
		},
	}
	raw, err := state.Encode()
	require.NoError(t, err)

	var decoded localstatequery.DebugNewEpochStateResult
	_, err = cbor.Decode(raw, &decoded)
	require.NoError(t, err)
	assert.EqualValues(t, 21, decoded.Epoch)
	assert.Equal(t, map[ledger.Blake2b224]uint64{ledger.Blake2b224(poolID): 3}, decoded.BlocksMadePrev)
	assert.Equal(t, map[ledger.Blake2b224]uint64{ledger.Blake2b224(poolID): 4}, decoded.BlocksMadeCur)

	parsed, err := conformance.ParseInitialState(raw)
	require.NoError(t, err)
	assert.EqualValues(t, 21, parsed.CurrentEpoch)
	assert.EqualValues(t, 1234, parsed.Treasury)

	require.Len(t, parsed.Utxos, len(utxos))
	for _, want := range utxos {
		got, ok := parsed.Utxos[fmt.Sprintf("%x#%d", want.TxId[:], want.Index)]
		require.True(t, ok, "utxo %d", want.Index)
		require.NotNil(t, got.Output)
		assert.Equal(t, want.Address.String(), got.Output.Address().String())
		assert.Equal(t, new(big.Int).SetUint64(want.Amount), got.Output.Amount())
		assert.Equal(t, want.DatumHash, got.Output.DatumHash(), "utxo %d", want.Index)
	}

	assert.Equal(t, map[mockledger.RewardAccountKey]bool{key(alice): true, key(bob): true}, parsed.StakeRegistrationsByCredential)
	assert.Equal(t, map[mockledger.RewardAccountKey]uint64{key(alice): 5, key(bob): 6}, parsed.RewardAccountBalances)
	assert.Equal(t, map[mockledger.RewardAccountKey]uint64{key(alice): 2, key(bob): 3}, parsed.StakeCredentialDeposits)
	assert.Equal(t, map[mockledger.RewardAccountKey]common.PoolKeyHash{key(alice): poolID}, parsed.PoolDelegationsByCredential)
	assert.Equal(t, map[mockledger.RewardAccountKey]common.Drep{
		key(alice): {Type: common.DrepTypeAddrKeyHash, Credential: drepKey.Credential.Bytes()},
		key(bob):   abstain,
	}, parsed.DRepDelegationsByCredential)
	assert.Equal(t, map[common.Blake2b224]bool{common.Blake2b224(poolID): true, common.Blake2b224(retiringID): true}, parsed.PoolRegistrations)
	assert.Equal(t, map[common.PoolKeyHash]mockledger.RewardAccountKey{poolID: key(alice), retiringID: key(alice)}, parsed.PoolRewardAccounts)

	assert.Equal(t, map[mockledger.RewardAccountKey]bool{key(drepKey): true, key(drepScript): true}, parsed.DRepRegistrationsByCredential)
	assert.Equal(t, map[mockledger.RewardAccountKey]uint64{key(drepKey): 40, key(drepScript): 41}, parsed.DRepExpiries)
	assert.Equal(t, map[mockledger.RewardAccountKey]uint64{key(drepKey): 500, key(drepScript): 600}, parsed.DRepDeposits)
	require.Contains(t, parsed.HotKeyAuthorizationsByCredential, key(cold))
	assert.Equal(t, hot.Credential, parsed.HotKeyAuthorizationsByCredential[key(cold)].Credential)
	assert.Equal(t, hot.CredType, parsed.HotKeyAuthorizationsByCredential[key(cold)].CredType)
	assert.Equal(t, map[mockledger.RewardAccountKey]bool{key(resigned): true}, parsed.CommitteeResignations)

	assert.Equal(t, map[mockledger.RewardAccountKey]uint64{key(cold): 50, key(resigned): 51}, parsed.CommitteeMembersByCredential)
	assert.Equal(t, big.NewRat(3, 5), parsed.CommitteeThreshold)
	require.NotNil(t, parsed.Constitution)
	assert.Equal(t, "https://constitution", parsed.Constitution.AnchorURL)
	assert.Equal(t, fill28(0xa2).Bytes(), parsed.Constitution.PolicyHash)
	assert.Equal(t, map[uint][]int64{2: {1, 2, 3}}, parsed.CostModels)

	rootID := fmt.Sprintf("%s#1", hex.EncodeToString(root.TransactionId[:]))
	assert.Equal(t, conformance.ProposalRoots{HardFork: &rootID}, parsed.ProposalRoots)
	require.Len(t, parsed.Proposals, 1)
	got := parsed.Proposals[fmt.Sprintf("%x#2", proposal.Id.TransactionId[:])]
	assert.Equal(t, common.GovActionTypeInfo, got.ActionType)
	assert.EqualValues(t, 100, got.Deposit)
	assert.EqualValues(t, 20, got.SubmittedEpoch)
	assert.EqualValues(t, 26, got.ExpiresAfter)
	require.NotNil(t, got.ReturnAccount)
	assert.Equal(t, key(alice), *got.ReturnAccount)
	assert.Equal(t, map[string]uint8{
		fmt.Sprintf("1:%x", hot.Credential[:]):        1,
		fmt.Sprintf("3:%x", drepScript.Credential[:]): 2,
		fmt.Sprintf("4:%x", poolID[:]):                0,
	}, got.Votes)
}

// TestParseInitialStateReadsNodePoolState requires the conformance parser to
// read the pools of a state a cardano-node wrote, whose PState leads with the
// VRF key index.
func TestParseInitialStateReadsNodePoolState(t *testing.T) {
	t.Parallel()

	file, err := os.ReadFile(devnetNodeState)
	require.NoError(t, err)
	parsed, err := conformance.ParseInitialState(at(t, file, 1, 0, 6, 1, 1, 1))
	require.NoError(t, err)

	pool1 := common.PoolKeyHash(hash28(t, "2b00dcd8850e3baa26295ce80c9a36898566e26665e14fe10950a6f7"))
	pool2 := common.PoolKeyHash(hash28(t, "b0f3f3effa2365ab4937cfd7dea054cb3fb7a5b1fb65bb99c436527c"))
	assert.Equal(t, map[common.Blake2b224]bool{
		common.Blake2b224(pool1): true, common.Blake2b224(pool2): true,
	}, parsed.PoolRegistrations)
	assert.Equal(t, map[common.PoolKeyHash]mockledger.RewardAccountKey{
		pool1: key(keyCred(hash28(t, "7e79be4605be2c6ead7fbdc62acad996aa3eb1d3086ee937dc24689f"))),
		pool2: key(keyCred(hash28(t, "8cd9e2a9f0cf28ce6b25cfb73777ad950319c07d0221103cb8280458"))),
	}, parsed.PoolRewardAccounts)
}
