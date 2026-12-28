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
	"github.com/blinklabs-io/gouroboros/ledger/conway"
	"github.com/blinklabs-io/ouroboros-mock/ledgerstate"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func rewardAddress(t *testing.T, cred common.Blake2b224) common.Address {
	t.Helper()
	addr, err := common.NewAddressFromBytes(append([]byte{0xe0}, cred.Bytes()...))
	require.NoError(t, err)
	return addr
}

func proposal(
	t *testing.T,
	id byte,
	deposit uint64,
	account common.Blake2b224,
	action common.GovAction,
	actionType common.GovActionType,
) ledgerstate.Proposal {
	t.Helper()
	return ledgerstate.Proposal{
		Id: common.GovActionId{TransactionId: fill32(id)},
		Procedure: conway.ConwayProposalProcedure{
			PPDeposit:       deposit,
			PPRewardAccount: rewardAddress(t, account),
			PPGovAction:     conway.ConwayGovAction{Type: uint(actionType), Action: action},
			PPAnchor:        common.GovAnchor{Url: "https://example.com/p", DataHash: fill32(id)},
		},
	}
}

func infoProposal(t *testing.T, id byte, deposit uint64, account common.Blake2b224) ledgerstate.Proposal {
	t.Helper()
	return proposal(t, id, deposit, account,
		&common.InfoGovAction{Type: uint(common.GovActionTypeInfo)}, common.GovActionTypeInfo)
}

func decodeUint(t *testing.T, raw cbor.RawMessage) (v uint64) {
	t.Helper()
	_, err := cbor.Decode(raw, &v)
	require.NoError(t, err)
	return v
}

// TestPoolDistrIncludesProposalDeposits follows computeDRepDistr: a proposal's
// deposit counts as stake of the pool its return account delegates to, when
// that pool is already in the distribution.
func TestPoolDistrIncludesProposalDeposits(t *testing.T) {
	t.Parallel()

	poolID := common.PoolKeyHash(fill28(1))
	idlePool := common.PoolKeyHash(fill28(9))
	alice, bob, carol := fill28(0x11), fill28(0x12), fill28(0x13)
	mkPool := func(id common.PoolKeyHash) ledgerstate.Pool {
		return ledgerstate.Pool{
			Operator: id, Margin: big.NewRat(0, 1), RewardAccount: keyCred(fill28(2)),
		}
	}
	for name, tc := range map[string]struct {
		proposals []ledgerstate.Proposal
		want      map[common.PoolKeyHash]uint64
	}{
		"none": {nil, map[common.PoolKeyHash]uint64{poolID: 1000}},
		"deposit of a delegator": {
			[]ledgerstate.Proposal{infoProposal(t, 1, 500, alice)},
			map[common.PoolKeyHash]uint64{poolID: 1500},
		},
		"deposits sum per pool": {
			[]ledgerstate.Proposal{
				infoProposal(t, 1, 500, alice),
				infoProposal(t, 2, 20, alice),
				infoProposal(t, 3, 7, bob),
			},
			map[common.PoolKeyHash]uint64{poolID: 1520},
		},
		"account without a pool": {
			[]ledgerstate.Proposal{infoProposal(t, 1, 500, carol)},
			map[common.PoolKeyHash]uint64{poolID: 1000},
		},
		"unregistered account": {
			[]ledgerstate.Proposal{infoProposal(t, 1, 500, fill28(0x14))},
			map[common.PoolKeyHash]uint64{poolID: 1000},
		},
		"pool outside the distribution": {
			[]ledgerstate.Proposal{infoProposal(t, 1, 500, bob)},
			map[common.PoolKeyHash]uint64{poolID: 1000},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			state := validationState()
			state.CertState.Pools = []ledgerstate.Pool{mkPool(poolID), mkPool(idlePool)}
			state.CertState.Accounts = []ledgerstate.Account{
				{Credential: keyCred(alice), Pool: &poolID},
				{Credential: keyCred(bob), Pool: &idlePool},
				{Credential: keyCred(carol)},
			}
			state.SnapShots.Mark.Stake = []ledgerstate.Stake{
				{Credential: keyCred(alice), Amount: 1000, Pool: poolID},
			}
			state.Governance.Proposals = tc.proposals
			encoded, err := state.Encode()
			require.NoError(t, err)

			got := map[common.PoolKeyHash]uint64{}
			for pool, raw := range byteMap(t, at(t, encoded, 3, 1, 1, 3, 6, 0, 3)) {
				got[common.PoolKeyHash(pool.Bytes())] = decodeUint(t, raw)
			}
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestEncodeRejectsDuplicateProposalIds(t *testing.T) {
	t.Parallel()

	account := fill28(0x11)
	for name, tc := range map[string]struct {
		change func(*ledgerstate.Governance)
		want   string
	}{
		"distinct proposals": {func(g *ledgerstate.Governance) {
			g.Proposals = []ledgerstate.Proposal{
				infoProposal(t, 1, 1, account), infoProposal(t, 2, 1, account),
			}
			g.Enacted = []ledgerstate.Proposal{infoProposal(t, 1, 1, account)}
		}, ""},
		"duplicate proposals": {func(g *ledgerstate.Governance) {
			g.Proposals = []ledgerstate.Proposal{
				infoProposal(t, 1, 1, account), infoProposal(t, 1, 2, account),
			}
		}, "duplicate proposal"},
		"duplicate enacted": {func(g *ledgerstate.Governance) {
			g.Enacted = []ledgerstate.Proposal{
				infoProposal(t, 1, 1, account), infoProposal(t, 1, 1, account),
			}
		}, "duplicate proposal"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			state := validationState()
			tc.change(&state.Governance)
			_, err := state.Encode()
			if tc.want == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.want)
		})
	}
}

// TestEnactedActionsTakeEffect follows the ledger's ENACT rule: each enacted
// action changes the ratified enact state, and the next epoch's parameters
// are the enact state's when a parameter or version changed. Every expected
// field is the encoding of an equivalent outer field.
func TestEnactedActionsTakeEffect(t *testing.T) {
	t.Parallel()

	cold1, cold2, cold3 := keyCred(fill28(0x31)), keyCred(fill28(0x32)), keyCred(fill28(0x33))
	account := fill28(0x11)
	base := func() ledgerstate.Governance {
		g := validationState().Governance
		g.Committee = &ledgerstate.Committee{
			Members:   []ledgerstate.CommitteeMember{{Cold: cold1, Expiry: 10}, {Cold: cold2, Expiry: 20}},
			Threshold: big.NewRat(1, 2),
		}
		g.Constitution = ledgerstate.Constitution{
			Anchor: common.GovAnchor{Url: "https://example.com/c", DataHash: fill32(0x71)},
		}
		g.PreviousPParams = testPParams()
		return g
	}
	id := func(b byte) *common.GovActionId {
		return &common.GovActionId{TransactionId: fill32(b)}
	}
	withdrawal := func(t *testing.T, cred common.Blake2b224, amount uint64) map[*common.Address]uint64 {
		addr := rewardAddress(t, cred)
		return map[*common.Address]uint64{&addr: amount}
	}
	withPParams := func(g *ledgerstate.Governance, change func(*conway.ConwayProtocolParameters)) {
		pp := *g.CurrentPParams
		change(&pp)
		g.CurrentPParams = &pp
	}

	type tc struct {
		enacted []ledgerstate.Proposal
		// expect changes the base governance into the one whose outer
		// fields equal the expected enact state.
		expect      func(*ledgerstate.Governance)
		withdrawals []byte
		futureNew   bool
	}
	minFee := uint(99)
	hardFork := &common.HardForkInitiationGovAction{Type: uint(common.GovActionTypeHardForkInitiation)}
	hardFork.ProtocolVersion.Major = 12
	update := &common.UpdateCommitteeGovAction{
		Type:        uint(common.GovActionTypeUpdateCommittee),
		Credentials: []common.Credential{cold1},
		CredEpochs:  map[*common.Credential]uint64{&cold3: 30},
		Quorum:      cbor.Rat{Rat: big.NewRat(3, 4)},
	}
	constitution := &common.NewConstitutionGovAction{Type: uint(common.GovActionTypeNewConstitution)}
	constitution.Constitution.Anchor = common.GovAnchor{Url: "https://example.com/new", DataHash: fill32(0x72)}
	constitution.Constitution.ScriptHash = fill28(0x73).Bytes()
	withdrawalsOf := func(entries ...[2]uint64) []byte { // {credential byte, amount}
		out := []byte{0xa0 | byte(len(entries))}
		for _, e := range entries {
			out = append(out, 0x82, 0x00, 0x58, 0x1c)
			out = append(out, fill28(byte(e[0])).Bytes()...)
			amount, err := cbor.Encode(e[1])
			require.NoError(t, err)
			out = append(out, amount...)
		}
		return out
	}

	for name, c := range map[string]tc{
		"info": {
			enacted: []ledgerstate.Proposal{infoProposal(t, 1, 1, account)},
			expect:  func(*ledgerstate.Governance) {},
		},
		"parameter change": {
			enacted: []ledgerstate.Proposal{proposal(t, 2, 1, account,
				&conway.ConwayParameterChangeGovAction{
					Type:        uint(common.GovActionTypeParameterChange),
					ParamUpdate: conway.ConwayProtocolParameterUpdate{MinFeeA: &minFee},
				}, common.GovActionTypeParameterChange)},
			expect: func(g *ledgerstate.Governance) {
				withPParams(g, func(pp *conway.ConwayProtocolParameters) { pp.MinFeeA = 99 })
				g.Roots.ProtocolParameters = id(2)
			},
			futureNew: true,
		},
		"hard fork": {
			enacted: []ledgerstate.Proposal{proposal(t, 3, 1, account, hardFork, common.GovActionTypeHardForkInitiation)},
			expect: func(g *ledgerstate.Governance) {
				withPParams(g, func(pp *conway.ConwayProtocolParameters) { pp.ProtocolVersion.Major = 12 })
				g.Roots.HardFork = id(3)
			},
			futureNew: true,
		},
		"treasury withdrawals": {
			enacted: []ledgerstate.Proposal{
				proposal(t, 4, 1, account, &common.TreasuryWithdrawalGovAction{
					Type: uint(common.GovActionTypeTreasuryWithdrawal), Withdrawals: withdrawal(t, fill28(0x21), 5),
				}, common.GovActionTypeTreasuryWithdrawal),
				proposal(t, 5, 1, account, &common.TreasuryWithdrawalGovAction{
					Type: uint(common.GovActionTypeTreasuryWithdrawal), Withdrawals: withdrawal(t, fill28(0x21), 7),
				}, common.GovActionTypeTreasuryWithdrawal),
				proposal(t, 6, 1, account, &common.TreasuryWithdrawalGovAction{
					Type: uint(common.GovActionTypeTreasuryWithdrawal), Withdrawals: withdrawal(t, fill28(0x22), 3),
				}, common.GovActionTypeTreasuryWithdrawal),
			},
			expect:      func(*ledgerstate.Governance) {},
			withdrawals: withdrawalsOf([2]uint64{0x21, 12}, [2]uint64{0x22, 3}),
		},
		"no confidence": {
			enacted: []ledgerstate.Proposal{proposal(t, 7, 1, account,
				&common.NoConfidenceGovAction{Type: uint(common.GovActionTypeNoConfidence)},
				common.GovActionTypeNoConfidence)},
			expect: func(g *ledgerstate.Governance) {
				g.Committee = nil
				g.Roots.ConstitutionalCommittee = id(7)
			},
		},
		"update committee": {
			enacted: []ledgerstate.Proposal{proposal(t, 8, 1, account, update, common.GovActionTypeUpdateCommittee)},
			expect: func(g *ledgerstate.Governance) {
				g.Committee = &ledgerstate.Committee{
					Members:   []ledgerstate.CommitteeMember{{Cold: cold2, Expiry: 20}, {Cold: cold3, Expiry: 30}},
					Threshold: big.NewRat(3, 4),
				}
				g.Roots.ConstitutionalCommittee = id(8)
			},
		},
		"new constitution": {
			enacted: []ledgerstate.Proposal{proposal(t, 9, 1, account, constitution, common.GovActionTypeNewConstitution)},
			expect: func(g *ledgerstate.Governance) {
				g.Constitution = ledgerstate.Constitution{
					Anchor: constitution.Constitution.Anchor, ScriptHash: constitution.Constitution.ScriptHash,
				}
				g.Roots.Constitution = id(9)
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			state := validationState()
			state.Governance = base()
			state.Governance.Enacted = c.enacted
			got, err := state.Encode()
			require.NoError(t, err)

			expected := validationState()
			expected.Governance = base()
			c.expect(&expected.Governance)
			want, err := expected.Encode()
			require.NoError(t, err)

			enact := at(t, got, 3, 1, 1, 3, 6, 1, 0)
			require.Len(t, items(t, enact), 7)
			same := func(field string, enactIdx int, wantRaw cbor.RawMessage) {
				t.Helper()
				assert.Equal(t, wantRaw, at(t, enact, enactIdx), field)
			}
			same("committee", 0, at(t, want, 3, 1, 1, 3, 1))
			same("constitution", 1, at(t, want, 3, 1, 1, 3, 2))
			same("current pparams", 2, at(t, want, 3, 1, 1, 3, 3))
			same("previous pparams", 3, at(t, got, 3, 1, 1, 3, 4))
			same("treasury", 4, cbor.RawMessage{0x00})
			if c.withdrawals == nil {
				c.withdrawals = []byte{0xa0}
			}
			same("withdrawals", 5, c.withdrawals)
			same("roots", 6, at(t, want, 3, 1, 1, 3, 0, 0))

			// Nothing outside the pulser changes before the epoch boundary.
			unchanged := encodeGovernance(t, base())
			assert.Equal(t, at(t, got, 3, 1, 1, 3, 1), at(t, unchanged, 3, 1, 1, 3, 1))
			assert.Equal(t, at(t, got, 3, 1, 1, 3, 3), at(t, unchanged, 3, 1, 1, 3, 3))
			assert.Equal(t, at(t, got, 3, 1, 1, 3, 0, 0), at(t, unchanged, 3, 1, 1, 3, 0, 0))

			future := at(t, got, 3, 1, 1, 3, 5)
			if c.futureNew {
				assert.Equal(t, append(cbor.RawMessage{0x82, 0x01}, at(t, want, 3, 1, 1, 3, 3)...), future)
				return
			}
			assert.Equal(t, cbor.RawMessage{0x81, 0x00}, future)
		})
	}
}

func encodeGovernance(t *testing.T, g ledgerstate.Governance) cbor.RawMessage {
	t.Helper()
	state := validationState()
	state.Governance = g
	out, err := state.Encode()
	require.NoError(t, err)
	return out
}

// TestEncodeRejectsNilEnactedInputs requires hand-built enacted actions with a
// nil pointer, nil map key or nil withdrawal address to return an error from
// Encode instead of panicking.
func TestEncodeRejectsNilEnactedInputs(t *testing.T) {
	t.Parallel()

	account := fill28(0x11)
	cold := keyCred(fill28(0x33))
	addr := rewardAddress(t, fill28(0x21))
	enact := func(
		action common.GovAction,
		actionType common.GovActionType,
	) []ledgerstate.Proposal {
		return []ledgerstate.Proposal{proposal(t, 1, 1, account, action, actionType)}
	}
	for name, c := range map[string]struct {
		enacted []ledgerstate.Proposal
		want    string
	}{
		"nil action": {
			enact(nil, common.GovActionTypeInfo), "unsupported enacted governance action",
		},
		"nil parameter change": {
			enact((*conway.ConwayParameterChangeGovAction)(nil), common.GovActionTypeParameterChange),
			"nil enacted governance action",
		},
		"nil hard fork": {
			enact((*common.HardForkInitiationGovAction)(nil), common.GovActionTypeHardForkInitiation),
			"nil enacted governance action",
		},
		"nil treasury withdrawal": {
			enact((*common.TreasuryWithdrawalGovAction)(nil), common.GovActionTypeTreasuryWithdrawal),
			"nil enacted governance action",
		},
		"nil no confidence": {
			enact((*common.NoConfidenceGovAction)(nil), common.GovActionTypeNoConfidence),
			"nil enacted governance action",
		},
		"nil update committee": {
			enact((*common.UpdateCommitteeGovAction)(nil), common.GovActionTypeUpdateCommittee),
			"nil enacted governance action",
		},
		"nil new constitution": {
			enact((*common.NewConstitutionGovAction)(nil), common.GovActionTypeNewConstitution),
			"nil enacted governance action",
		},
		"nil info": {
			enact((*common.InfoGovAction)(nil), common.GovActionTypeInfo),
			"nil enacted governance action",
		},
		"nil committee key": {
			enact(&common.UpdateCommitteeGovAction{
				Type:       uint(common.GovActionTypeUpdateCommittee),
				CredEpochs: map[*common.Credential]uint64{nil: 30},
				Quorum:     cbor.Rat{Rat: big.NewRat(1, 2)},
			}, common.GovActionTypeUpdateCommittee),
			"nil committee credential",
		},
		"nil withdrawal address": {
			enact(&common.TreasuryWithdrawalGovAction{
				Type:        uint(common.GovActionTypeTreasuryWithdrawal),
				Withdrawals: map[*common.Address]uint64{nil: 5},
			}, common.GovActionTypeTreasuryWithdrawal),
			"nil withdrawal address",
		},
		"valid committee key": {
			enact(&common.UpdateCommitteeGovAction{
				Type:       uint(common.GovActionTypeUpdateCommittee),
				CredEpochs: map[*common.Credential]uint64{&cold: 30},
				Quorum:     cbor.Rat{Rat: big.NewRat(1, 2)},
			}, common.GovActionTypeUpdateCommittee),
			"",
		},
		"valid withdrawal address": {
			enact(&common.TreasuryWithdrawalGovAction{
				Type:        uint(common.GovActionTypeTreasuryWithdrawal),
				Withdrawals: map[*common.Address]uint64{&addr: 5},
			}, common.GovActionTypeTreasuryWithdrawal),
			"",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			state := validationState()
			state.Governance.Enacted = c.enacted
			var err error
			require.NotPanics(t, func() { _, err = state.Encode() })
			if c.want == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, c.want)
		})
	}
}
