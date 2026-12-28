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

package ledgerstate

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"reflect"
	"slices"

	"github.com/blinklabs-io/gouroboros/cbor"
	"github.com/blinklabs-io/gouroboros/ledger/common"
	"github.com/blinklabs-io/gouroboros/ledger/conway"
)

func compareActionIds(a, b common.GovActionId) int {
	return cmp.Or(
		bytes.Compare(a.TransactionId[:], b.TransactionId[:]),
		cmp.Compare(a.GovActionIdx, b.GovActionIdx),
	)
}

func (e *encoder) actionId(id common.GovActionId) cbor.RawMessage {
	return record(e.value(id.TransactionId[:]), e.value(id.GovActionIdx))
}

func (e *encoder) vote(v common.Vote) cbor.RawMessage {
	if uint8(v) > common.GovVoteAbstain {
		e.fail(fmt.Errorf("unknown vote %d", v))
	}
	return e.value(uint8(v))
}

func (e *encoder) votes(votes []Vote) cbor.RawMessage {
	entries := make([]entry[common.Credential], len(votes))
	for i, v := range votes {
		entries[i] = entry[common.Credential]{v.Voter, e.vote(v.Vote)}
	}
	return e.credentialMap(entries)
}

// actionStates encodes a sequence of GovActionState records in input order.
func (e *encoder) actionStates(proposals []Proposal) cbor.RawMessage {
	items := make([]cbor.RawMessage, len(proposals))
	for i, p := range proposals {
		items[i] = record(
			e.actionId(p.Id),
			e.votes(p.CommitteeVotes),
			e.votes(p.DRepVotes),
			poolMap(e, p.PoolVotes, e.vote),
			e.value(&p.Procedure),
			e.value(p.ProposedIn),
			e.value(p.ExpiresAfter),
		)
	}
	return list(items)
}

func (e *encoder) roots(r ProposalRoots) cbor.RawMessage {
	root := func(id *common.GovActionId) cbor.RawMessage {
		if id == nil {
			return maybe(nil)
		}
		return maybe(e.actionId(*id))
	}
	return record(
		root(r.ProtocolParameters),
		root(r.HardFork),
		root(r.ConstitutionalCommittee),
		root(r.Constitution),
	)
}

func (e *encoder) committee(c *Committee) cbor.RawMessage {
	if c == nil {
		return maybe(nil)
	}
	members := make([]entry[common.Credential], len(c.Members))
	for i, m := range c.Members {
		members[i] = entry[common.Credential]{m.Cold, e.value(m.Expiry)}
	}
	return maybe(record(e.credentialMap(members), e.unitInterval(c.Threshold, "committee threshold")))
}

func (e *encoder) constitution(c Constitution) cbor.RawMessage {
	var script cbor.RawMessage
	if len(c.ScriptHash) > 0 {
		if len(c.ScriptHash) != len(common.Blake2b224{}) {
			e.fail(errors.New("constitution script hash must be 28 bytes"))
		}
		script = e.value(c.ScriptHash)
	}
	return record(e.anchor(&c.Anchor), orNull(script))
}

// compareDReps follows the ledger's DRep constructor order, which is the
// order of the wire tags.
func compareDReps(a, b common.Drep) int {
	return cmp.Or(cmp.Compare(a.Type, b.Type), bytes.Compare(a.Credential, b.Credential))
}

// credentialKey identifies a credential in a map, which common.Credential
// cannot, as it embeds a slice.
type credentialKey struct {
	credType uint
	hash     common.Blake2b224
}

func keyOf(c common.Credential) credentialKey {
	return credentialKey{c.CredType, c.Credential}
}

func (k credentialKey) credential() common.Credential {
	return common.Credential{CredType: k.credType, Credential: k.hash}
}

// enactState is the ratification pulser's EnactState, which the ledger's
// ENACT rule changes once per enacted action.
type enactState struct {
	committee    *Committee
	constitution Constitution
	current      *conway.ConwayProtocolParameters
	withdrawals  map[credentialKey]uint64
	roots        ProposalRoots
	// paramsChanged is set when an action changed the parameters or the
	// protocol version, which makes them the next epoch's parameters.
	paramsChanged bool
}

// uniqueProposals rejects proposals sharing an action id: the ledger keeps
// one proposal per id, while the deposit pot would count both.
func (e *encoder) uniqueProposals(proposals []Proposal) {
	seen := make(map[common.GovActionId]struct{}, len(proposals))
	for _, p := range proposals {
		if _, ok := seen[p.Id]; ok {
			e.fail(fmt.Errorf("duplicate proposal %x#%d", p.Id.TransactionId[:], p.Id.GovActionIdx))
		}
		seen[p.Id] = struct{}{}
	}
}

func (e *encoder) stakeCredential(a common.Address) common.Credential {
	cred, ok := a.StakeCredential()
	if !ok {
		e.fail(errors.New("account address has no stake credential"))
	}
	return cred
}

// isNilAction reports whether the action is a nil interface or a typed nil
// pointer, which cannot be inspected without a nil dereference.
func isNilAction(action common.GovAction) bool {
	if action == nil {
		return false
	}
	v := reflect.ValueOf(action)
	return v.Kind() == reflect.Pointer && v.IsNil()
}

// enact applies the enacted proposals in order, as the ledger's ENACT rule does.
func (e *encoder) enact(g Governance) enactState {
	st := enactState{
		constitution: g.Constitution,
		current:      g.CurrentPParams,
		withdrawals:  map[credentialKey]uint64{},
		roots:        g.Roots,
	}
	if g.Committee != nil {
		committee := *g.Committee
		committee.Members = slices.Clone(committee.Members)
		st.committee = &committee
	}
	updateParams := func(change func(*conway.ConwayProtocolParameters)) {
		updated := *st.current
		updated.CostModels = common.CloneCostModels(updated.CostModels)
		change(&updated)
		st.current = &updated
		st.paramsChanged = true
	}
	for i := range g.Enacted {
		id := &g.Enacted[i].Id
		action := g.Enacted[i].Procedure.PPGovAction.Action
		if isNilAction(action) {
			e.fail(fmt.Errorf("nil enacted governance action %T", action))
			continue
		}
		switch a := action.(type) {
		case *conway.ConwayParameterChangeGovAction:
			updateParams(func(pp *conway.ConwayProtocolParameters) {
				if err := pp.ApplyUpdate(&a.ParamUpdate); err != nil {
					e.fail(err)
				}
			})
			st.roots.ProtocolParameters = id
		case *common.HardForkInitiationGovAction:
			updateParams(func(pp *conway.ConwayProtocolParameters) {
				pp.ProtocolVersion.Major = a.ProtocolVersion.Major
				pp.ProtocolVersion.Minor = a.ProtocolVersion.Minor
			})
			st.roots.HardFork = id
		case *common.TreasuryWithdrawalGovAction:
			for addr, amount := range a.Withdrawals {
				if addr == nil {
					e.fail(errors.New("nil withdrawal address in enacted treasury withdrawal"))
					continue
				}
				cred := keyOf(e.stakeCredential(*addr))
				st.withdrawals[cred] = e.sum(st.withdrawals[cred], amount)
			}
		case *common.NoConfidenceGovAction:
			st.committee = nil
			st.roots.ConstitutionalCommittee = id
		case *common.UpdateCommitteeGovAction:
			members := map[credentialKey]uint64{}
			if st.committee != nil {
				for _, m := range st.committee.Members {
					members[keyOf(m.Cold)] = m.Expiry
				}
			}
			for _, removed := range a.Credentials {
				delete(members, keyOf(removed))
			}
			for cred, expiry := range a.CredEpochs {
				if cred == nil {
					e.fail(errors.New("nil committee credential in enacted committee update"))
					continue
				}
				members[keyOf(*cred)] = expiry
			}
			committee := &Committee{Threshold: a.Quorum.Rat}
			for cold, expiry := range members {
				committee.Members = append(committee.Members, CommitteeMember{Cold: cold.credential(), Expiry: expiry})
			}
			st.committee = committee
			st.roots.ConstitutionalCommittee = id
		case *common.NewConstitutionGovAction:
			st.constitution = Constitution{
				Anchor:     a.Constitution.Anchor,
				ScriptHash: a.Constitution.ScriptHash,
			}
			st.roots.Constitution = id
		case *common.InfoGovAction:
		default:
			e.fail(fmt.Errorf("unsupported enacted governance action %T", a))
		}
	}
	return st
}

// govState encodes the ConwayGovState. Its ratification pulser is written
// completed, holding the DRep and pool stake it was computed from.
func (e *encoder) govState(
	g Governance,
	drepStates cbor.RawMessage,
	mark stakeSnapShot,
	accounts []Account,
) cbor.RawMessage {
	if g.CurrentPParams == nil {
		e.fail(errors.New("current protocol parameters are required"))
		return nil
	}
	e.uniqueProposals(g.Proposals)
	e.uniqueProposals(g.Enacted)
	enacted := e.enact(g)
	current := e.value(g.CurrentPParams)
	previous := current
	if g.PreviousPParams != nil {
		previous = e.value(g.PreviousPParams)
	}
	roots := e.roots(g.Roots)
	committee := e.committee(g.Committee)
	constitution := e.constitution(g.Constitution)

	drepStake := make([]entry[common.Drep], len(g.DRepStake))
	for i, d := range g.DRepStake {
		drepStake[i] = entry[common.Drep]{d.DRep, e.value(d.Amount)}
	}
	poolStake := map[common.PoolKeyHash]uint64{}
	for operator, pool := range mark.pools {
		if pool.delegators > 0 {
			poolStake[operator] = pool.stake
		}
	}
	// As in the ledger's computeDRepDistr, a proposal deposit counts for the
	// pool its return account delegates to, once that pool has stake.
	deposits := map[credentialKey]uint64{}
	for _, p := range g.Proposals {
		if cred, ok := p.Procedure.PPRewardAccount.StakeCredential(); ok {
			deposits[keyOf(cred)] = e.sum(deposits[keyOf(cred)], p.Procedure.PPDeposit)
		}
	}
	for _, a := range accounts {
		if a.Pool == nil {
			continue
		}
		if stake, ok := poolStake[*a.Pool]; ok {
			poolStake[*a.Pool] = e.sum(stake, deposits[keyOf(a.Credential)])
		}
	}
	snapshot := record(
		e.actionStates(g.Proposals),
		ledgerMap(e, drepStake, compareDReps, e.drep),
		drepStates,
		e.uintPoolMap(poolStake),
	)

	expired := slices.Clone(g.Expired)
	slices.SortFunc(expired, compareActionIds)
	expiredItems := make([]cbor.RawMessage, len(expired))
	for i, id := range expired {
		expiredItems[i] = e.actionId(id)
	}
	withdrawals := make([]entry[common.Credential], 0, len(enacted.withdrawals))
	for cred, amount := range enacted.withdrawals {
		withdrawals = append(withdrawals, entry[common.Credential]{cred.credential(), e.value(amount)})
	}
	futurePParams := record(e.value(0))
	if enacted.paramsChanged {
		futurePParams = record(e.value(1), e.value(enacted.current))
	}
	ratifyState := record(
		record(
			e.committee(enacted.committee),
			e.constitution(enacted.constitution),
			e.value(enacted.current),
			previous,
			// The ratification result leaves no treasury behind.
			e.value(0),
			e.credentialMap(withdrawals),
			e.roots(enacted.roots),
		),
		e.actionStates(g.Enacted),
		set(expiredItems),
		e.value(g.Delayed),
	)
	return record(
		record(roots, e.actionStates(g.Proposals)),
		committee,
		constitution,
		current,
		previous,
		futurePParams,
		record(snapshot, ratifyState),
	)
}
