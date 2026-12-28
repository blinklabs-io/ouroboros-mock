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
	"bytes"
	_ "embed"
	"math/big"

	"github.com/blinklabs-io/gouroboros/cbor"
	"github.com/blinklabs-io/gouroboros/ledger/common"
	"github.com/blinklabs-io/gouroboros/ledger/conway"
	"github.com/blinklabs-io/ouroboros-mock/ledgerstate"
)

//go:generate go run ../scripts/gen-ledger-state -out ledgerstate/conway_new_epoch_state.cbor

//go:embed ledgerstate/conway_new_epoch_state.cbor
var conwayLedgerStateCBOR []byte

// ConwayLedgerStateCBOR returns the encoded form of ConwayLedgerState.
func ConwayLedgerStateCBOR() []byte {
	return bytes.Clone(conwayLedgerStateCBOR)
}

// ConwayLedgerState returns the typed inputs of a small Conway testnet ledger
// state: two accounts, one with a key and one with a script credential, a
// pool, a DRep, a committee member, two UTxOs and one Info proposal. Callers
// may change the result and encode it.
func ConwayLedgerState() ledgerstate.NewEpochState {
	hash28 := func(b byte) common.Blake2b224 {
		return common.Blake2b224(bytes.Repeat([]byte{b}, 28))
	}
	hash32 := func(b byte) common.Blake2b256 {
		return common.Blake2b256(bytes.Repeat([]byte{b}, 32))
	}
	keyCredential := func(b byte) common.Credential {
		return common.Credential{CredType: common.CredentialTypeAddrKeyHash, Credential: hash28(b)}
	}
	scriptCredential := func(b byte) common.Credential {
		return common.Credential{CredType: common.CredentialTypeScriptHash, Credential: hash28(b)}
	}
	// Both arguments are fixed-size, so the address cannot fail to build.
	address := func(addrType uint8, stake common.Blake2b224) common.Address {
		payment := hash28(0x01)
		var stakeBytes []byte
		if addrType == common.AddressTypeKeyKey {
			stakeBytes = stake.Bytes()
		}
		ret, err := common.NewAddressFromParts(
			addrType, common.AddressNetworkTestnet, payment.Bytes(), stakeBytes,
		)
		if err != nil {
			panic(err)
		}
		return ret
	}

	alice, bob, drep := keyCredential(0x11), scriptCredential(0x12), keyCredential(0x21)
	cold, hot := keyCredential(0x31), keyCredential(0x32)
	poolID := common.PoolKeyHash(hash28(0x41))
	aliceDRep := common.Drep{Type: common.DrepTypeAddrKeyHash, Credential: drep.Credential.Bytes()}
	rewardAccount, err := common.NewAddressFromBytes(
		append([]byte{0xe0}, alice.Credential.Bytes()...),
	)
	if err != nil {
		panic(err)
	}
	stake := func() ledgerstate.SnapShot {
		return ledgerstate.SnapShot{Stake: []ledgerstate.Stake{
			{Credential: alice, Amount: 1_000_000_000, Pool: poolID},
		}}
	}

	return ledgerstate.NewEpochState{
		Epoch:              100,
		BlocksMadePrevious: map[common.PoolKeyHash]uint64{poolID: 20},
		BlocksMadeCurrent:  map[common.PoolKeyHash]uint64{poolID: 5},
		Treasury:           1_000_000_000_000,
		Reserves:           13_000_000_000_000_000,
		CertState: ledgerstate.CertState{
			Accounts: []ledgerstate.Account{
				{Credential: alice, Rewards: 3_000_000, Deposit: 2_000_000, Pool: &poolID, DRep: &aliceDRep},
				{Credential: bob, Deposit: 2_000_000, DRep: &common.Drep{Type: common.DrepTypeAbstain}},
			},
			Pools: []ledgerstate.Pool{{
				Operator:      poolID,
				VrfKeyHash:    hash32(0x42),
				Pledge:        100_000_000,
				Cost:          340_000_000,
				Margin:        big.NewRat(1, 20),
				RewardAccount: alice,
				Owners:        []common.Blake2b224{alice.Credential},
				Deposit:       500_000_000,
			}},
			DReps: []ledgerstate.DRep{{
				Credential: drep, Expiry: 120, Deposit: 500_000_000,
			}},
			Committee:     []ledgerstate.CommitteeAuthorization{{Cold: cold, Hot: &hot}},
			DormantEpochs: 1,
		},
		UTxOs: []ledgerstate.UTxO{
			{TxId: hash32(0x51), Address: address(common.AddressTypeKeyKey, alice.Credential), Amount: 1_000_000_000},
			{TxId: hash32(0x52), Index: 1, Address: address(common.AddressTypeKeyNone, common.Blake2b224{}), Amount: 5_000_000},
		},
		Fees: 1_000_000,
		Governance: ledgerstate.Governance{
			Proposals: []ledgerstate.Proposal{{
				Id:        common.GovActionId{TransactionId: hash32(0x61)},
				DRepVotes: []ledgerstate.Vote{{Voter: drep, Vote: common.Vote(common.GovVoteYes)}},
				Procedure: conway.ConwayProposalProcedure{
					PPDeposit:       100_000_000_000,
					PPRewardAccount: rewardAccount,
					PPGovAction: conway.ConwayGovAction{
						Type:   uint(common.GovActionTypeInfo),
						Action: &common.InfoGovAction{Type: uint(common.GovActionTypeInfo)},
					},
					PPAnchor: common.GovAnchor{Url: "https://example.com/proposal", DataHash: hash32(0x62)},
				},
				ProposedIn:   99,
				ExpiresAfter: 105,
			}},
			Committee: &ledgerstate.Committee{
				Members:   []ledgerstate.CommitteeMember{{Cold: cold, Expiry: 200}},
				Threshold: big.NewRat(2, 3),
			},
			Constitution: ledgerstate.Constitution{
				Anchor: common.GovAnchor{Url: "https://example.com/constitution", DataHash: hash32(0x71)},
			},
			CurrentPParams: conwayLedgerStatePParams(),
		},
		SnapShots: ledgerstate.SnapShots{Mark: stake(), Set: stake(), Go: stake()},
	}
}

func conwayLedgerStatePParams() *conway.ConwayProtocolParameters {
	rat := func(num, den int64) *cbor.Rat {
		return &cbor.Rat{Rat: big.NewRat(num, den)}
	}
	threshold := func() cbor.Rat { return *rat(2, 3) }
	return &conway.ConwayProtocolParameters{
		MinFeeA: 44, MinFeeB: 155381, MaxBlockBodySize: 90112, MaxTxSize: 16384,
		MaxBlockHeaderSize: 1100, KeyDeposit: 2_000_000, PoolDeposit: 500_000_000,
		MaxEpoch: 18, NOpt: 500, A0: rat(3, 10), Rho: rat(3, 1000), Tau: rat(1, 5),
		ProtocolVersion: common.ProtocolParametersProtocolVersion{Major: 11},
		MinPoolCost:     170_000_000,
		AdaPerUtxoByte:  4310,
		CostModels:      map[uint][]int64{2: {100788, 420, 1}},
		ExecutionCosts:  common.ExUnitPrice{MemPrice: rat(577, 10_000), StepPrice: rat(721, 10_000_000)},
		MaxTxExUnits:    common.ExUnits{Memory: 14_000_000, Steps: 10_000_000_000},
		MaxBlockExUnits: common.ExUnits{Memory: 62_000_000, Steps: 20_000_000_000},
		MaxValueSize:    5000, CollateralPercentage: 150, MaxCollateralInputs: 3,
		PoolVotingThresholds: conway.PoolVotingThresholds{
			MotionNoConfidence: threshold(), CommitteeNormal: threshold(),
			CommitteeNoConfidence: threshold(), HardForkInitiation: threshold(),
			PpSecurityGroup: threshold(),
		},
		DRepVotingThresholds: conway.DRepVotingThresholds{
			MotionNoConfidence: threshold(), CommitteeNormal: threshold(),
			CommitteeNoConfidence: threshold(), UpdateToConstitution: threshold(),
			HardForkInitiation: threshold(), PpNetworkGroup: threshold(),
			PpEconomicGroup: threshold(), PpTechnicalGroup: threshold(),
			PpGovGroup: threshold(), TreasuryWithdrawal: threshold(),
		},
		MinCommitteeSize: 7, CommitteeTermLimit: 146, GovActionValidityPeriod: 6,
		GovActionDeposit: 100_000_000_000, DRepDeposit: 500_000_000,
		DRepInactivityPeriod: 20, MinFeeRefScriptCostPerByte: rat(15, 1),
	}
}
