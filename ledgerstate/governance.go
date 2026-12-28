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
	"slices"

	"github.com/blinklabs-io/gouroboros/cbor"
	"github.com/blinklabs-io/gouroboros/ledger/common"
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

// govState encodes the ConwayGovState. Its ratification pulser is written
// completed, holding the DRep and pool stake it was computed from.
func (e *encoder) govState(
	g Governance,
	drepStates cbor.RawMessage,
	mark stakeSnapShot,
) cbor.RawMessage {
	if g.CurrentPParams == nil {
		e.fail(errors.New("current protocol parameters are required"))
		return nil
	}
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
	enactState := record(
		committee,
		constitution,
		current,
		previous,
		// The pulser's treasury and pending withdrawals.
		e.value(0),
		collection(majorMap, 0, nil),
		roots,
	)
	ratifyState := record(
		enactState,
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
		// No protocol parameter update is pending.
		record(e.value(0)),
		record(snapshot, ratifyState),
	)
}
