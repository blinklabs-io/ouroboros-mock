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
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"math/big"
	"slices"

	"github.com/blinklabs-io/gouroboros/cbor"
	"github.com/blinklabs-io/gouroboros/ledger/common"
)

// vrfKeyIndexProtocolVersion is the first protocol major version at which the
// ledger indexes pool VRF keys.
const vrfKeyIndexProtocolVersion = 11

func (e *encoder) rat(r *big.Rat, name string) cbor.RawMessage {
	if r == nil {
		e.fail(fmt.Errorf("%s is required", name))
		return nil
	}
	return e.value(&cbor.Rat{Rat: r})
}

// unitInterval encodes a rational the ledger decodes as a UnitInterval, which
// rejects values outside [0, 1].
func (e *encoder) unitInterval(r *big.Rat, name string) cbor.RawMessage {
	if r != nil && (r.Sign() < 0 || r.Cmp(big.NewRat(1, 1)) > 0) {
		e.fail(fmt.Errorf("%s must be within [0, 1]", name))
	}
	return e.rat(r, name)
}

func (e *encoder) anchor(a *common.GovAnchor) cbor.RawMessage {
	if a == nil {
		return nil
	}
	return record(e.value(a.Url), e.value(a.DataHash[:]))
}

// drep encodes a DRep, whose key and script forms carry a 28-byte credential
// and whose predefined forms carry none.
func (e *encoder) drep(d common.Drep) cbor.RawMessage {
	switch d.Type {
	case common.DrepTypeAddrKeyHash, common.DrepTypeScriptHash:
		if len(d.Credential) != len(common.Blake2b224{}) {
			e.fail(errors.New("drep credential must be 28 bytes"))
		}
	case common.DrepTypeAbstain, common.DrepTypeNoConfidence:
		if len(d.Credential) != 0 {
			e.fail(errors.New("predefined drep must have no credential"))
		}
	default:
		e.fail(fmt.Errorf("unknown drep type %d", d.Type))
	}
	return e.value(d)
}

func (e *encoder) account(a Account) cbor.RawMessage {
	var pool, drep cbor.RawMessage
	if a.Pool != nil {
		pool = e.value(a.Pool[:])
	}
	if a.DRep != nil {
		drep = e.drep(*a.DRep)
	}
	return record(e.value(a.Rewards), e.value(a.Deposit), orNull(pool), orNull(drep))
}

func (e *encoder) relays(relays []common.PoolRelay) cbor.RawMessage {
	items := make([]cbor.RawMessage, len(relays))
	for i := range relays {
		items[i] = e.value(&relays[i])
	}
	return list(items)
}

func (e *encoder) metadata(m *common.PoolMetadata) cbor.RawMessage {
	if m == nil {
		return nil
	}
	return record(e.value(m.Url), e.value(m.Hash[:]))
}

func (e *encoder) owners(owners []common.Blake2b224) cbor.RawMessage {
	sorted := slices.Clone(owners)
	slices.SortFunc(sorted, func(a, b common.Blake2b224) int { return bytes.Compare(a[:], b[:]) })
	items := make([]cbor.RawMessage, len(sorted))
	for i := range sorted {
		items[i] = e.value(sorted[i][:])
	}
	return set(items)
}

// poolsByOperator indexes pools, rejecting repeated operators.
func (e *encoder) poolsByOperator(pools []Pool) map[common.PoolKeyHash]Pool {
	ret := make(map[common.PoolKeyHash]Pool, len(pools))
	for _, pool := range pools {
		if _, ok := ret[pool.Operator]; ok {
			e.fail(fmt.Errorf("duplicate pool %x", pool.Operator[:]))
		}
		ret[pool.Operator] = pool
	}
	return ret
}

// poolState is the ledger's StakePoolState. The empty list is its BLS key,
// which no Conway pool registers.
func (e *encoder) poolState(p Pool, delegators []common.Credential) cbor.RawMessage {
	return record(
		e.value(p.VrfKeyHash[:]),
		record(),
		e.value(p.Pledge),
		e.value(p.Cost),
		e.unitInterval(p.Margin, "pool margin"),
		e.credential(p.RewardAccount),
		e.owners(p.Owners),
		e.relays(p.Relays),
		maybe(e.metadata(p.Metadata)),
		e.value(p.Deposit),
		e.credentialSet(delegators),
	)
}

// poolParams is the ledger's StakePoolParams, the form of a staged
// re-registration.
func (e *encoder) poolParams(p Pool, network uint8) cbor.RawMessage {
	header := byte(0xe0)
	switch p.RewardAccount.CredType {
	case common.CredentialTypeAddrKeyHash:
	case common.CredentialTypeScriptHash:
		header = 0xf0
	default:
		e.fail(errors.New("unknown credential type"))
	}
	return record(
		e.value(p.Operator[:]),
		e.value(p.VrfKeyHash[:]),
		e.value(p.Pledge),
		e.value(p.Cost),
		e.unitInterval(p.Margin, "pool margin"),
		e.value(append([]byte{header | network}, p.RewardAccount.Credential[:]...)),
		e.owners(p.Owners),
		e.relays(p.Relays),
		orNull(e.metadata(p.Metadata)),
	)
}

func (e *encoder) drepStates(c CertState) cbor.RawMessage {
	entries := make([]entry[common.Credential], 0, len(c.DReps))
	for _, drep := range c.DReps {
		var delegators []common.Credential
		for _, account := range c.Accounts {
			d := account.DRep
			if d != nil &&
				(d.Type == common.DrepTypeAddrKeyHash || d.Type == common.DrepTypeScriptHash) &&
				uint(d.Type) == drep.Credential.CredType && // #nosec G115 -- 0 or 1
				bytes.Equal(d.Credential, drep.Credential.Credential[:]) {
				delegators = append(delegators, account.Credential)
			}
		}
		entries = append(entries, entry[common.Credential]{drep.Credential, record(
			e.value(drep.Expiry),
			maybe(e.anchor(drep.Anchor)),
			e.value(drep.Deposit),
			e.credentialSet(delegators),
		)})
	}
	return e.credentialMap(entries)
}

// certState encodes [vState, pState, dState].
func (e *encoder) certState(c CertState, protocolMajor uint) cbor.RawMessage {
	committee := make([]entry[common.Credential], 0, len(c.Committee))
	for _, auth := range c.Committee {
		status := record(e.value(1), maybe(e.anchor(auth.ResignationAnchor)))
		if auth.Hot != nil {
			status = record(e.value(0), e.credential(*auth.Hot))
		}
		committee = append(committee, entry[common.Credential]{auth.Cold, status})
	}
	vState := record(e.drepStates(c), e.credentialMap(committee), e.value(c.DormantEpochs))

	delegators := map[common.PoolKeyHash][]common.Credential{}
	accounts := make([]entry[common.Credential], 0, len(c.Accounts))
	for _, a := range c.Accounts {
		accounts = append(accounts, entry[common.Credential]{a.Credential, e.account(a)})
		if a.Pool != nil {
			delegators[*a.Pool] = append(delegators[*a.Pool], a.Credential)
		}
	}

	pools := map[common.PoolKeyHash]cbor.RawMessage{}
	vrfKeys := map[common.Blake2b256]uint64{}
	registered := e.poolsByOperator(c.Pools)
	for operator, p := range registered {
		pools[operator] = e.poolState(p, delegators[operator])
		if protocolMajor >= vrfKeyIndexProtocolVersion {
			vrfKeys[p.VrfKeyHash]++
		}
	}
	future := map[common.PoolKeyHash]cbor.RawMessage{}
	if c.NetworkId > common.AddressNetworkMainnet {
		e.fail(fmt.Errorf("unknown network %d", c.NetworkId))
	}
	for operator, p := range e.poolsByOperator(c.FuturePools) {
		active, ok := registered[operator]
		if !ok {
			e.fail(fmt.Errorf("future pool %x is not registered", operator[:]))
		}
		// A future key counts only when it differs from the active one.
		if protocolMajor >= vrfKeyIndexProtocolVersion && ok &&
			p.VrfKeyHash != active.VrfKeyHash {
			vrfKeys[p.VrfKeyHash]++
		}
		future[operator] = e.poolParams(p, c.NetworkId)
	}
	for operator := range c.Retiring {
		if _, ok := pools[operator]; !ok {
			e.fail(fmt.Errorf("retiring pool %x is not registered", operator[:]))
		}
	}
	vrfEntries := make([]entry[common.Blake2b256], 0, len(vrfKeys))
	for vrf, count := range vrfKeys {
		vrfEntries = append(vrfEntries, entry[common.Blake2b256]{vrf, e.value(count)})
	}
	raw := func(v cbor.RawMessage) cbor.RawMessage { return v }
	pState := record(
		ledgerMap(e, vrfEntries,
			func(a, b common.Blake2b256) int { return bytes.Compare(a[:], b[:]) },
			func(k common.Blake2b256) cbor.RawMessage { return e.value(k[:]) }),
		poolMap(e, pools, raw),
		poolMap(e, future, raw),
		e.uintPoolMap(c.Retiring),
	)

	genesis := make([]entry[common.Blake2b224], 0, len(c.GenesisDelegation))
	for _, g := range c.GenesisDelegation {
		genesis = append(genesis, entry[common.Blake2b224]{
			g.GenesisKeyHash,
			record(e.value(g.DelegateKeyHash[:]), e.value(g.VrfKeyHash[:])),
		})
	}
	emptyMap := collection(majorMap, 0, nil)
	dState := record(
		e.credentialMap(accounts),
		emptyMap,
		ledgerMap(e, genesis,
			func(a, b common.Blake2b224) int { return bytes.Compare(a[:], b[:]) },
			func(k common.Blake2b224) cbor.RawMessage { return e.value(k[:]) }),
		// Instantaneous rewards, which Conway no longer accumulates.
		record(emptyMap, emptyMap, e.value(0), e.value(0)),
	)
	return record(vState, pState, dState)
}

// deposited is the deposit pot the ledger holds for everything registered.
func (e *encoder) deposited(s NewEpochState) uint64 {
	var total uint64
	for _, a := range s.CertState.Accounts {
		total = e.sum(total, a.Deposit)
	}
	for _, p := range s.CertState.Pools {
		total = e.sum(total, p.Deposit)
	}
	for _, d := range s.CertState.DReps {
		total = e.sum(total, d.Deposit)
	}
	for _, p := range s.Governance.Proposals {
		total = e.sum(total, p.Procedure.PPDeposit)
	}
	return total
}

type stakeSnapShot struct {
	encoded cbor.RawMessage
	total   uint64
	pools   map[common.PoolKeyHash]snapShotPool
}

type snapShotPool struct {
	stake      uint64
	delegators uint64
	ownerStake uint64
	owners     []common.Blake2b224
	params     Pool
}

// snapShot encodes [activeStake, stakePoolSnapShots].
func (e *encoder) snapShot(s SnapShot, registered []Pool) stakeSnapShot {
	params := s.Pools
	if params == nil {
		params = registered
	}
	ret := stakeSnapShot{pools: map[common.PoolKeyHash]snapShotPool{}}
	for operator, p := range e.poolsByOperator(params) {
		ret.pools[operator] = snapShotPool{params: p}
	}
	active := make([]entry[common.Credential], 0, len(s.Stake))
	for _, stake := range s.Stake {
		pool, ok := ret.pools[stake.Pool]
		if !ok {
			e.fail(fmt.Errorf("snapshot stake delegates to unknown pool %x", stake.Pool[:]))
			continue
		}
		if stake.Amount == 0 {
			e.fail(errors.New("snapshot stake amount must be positive"))
		}
		ret.total = e.sum(ret.total, stake.Amount)
		pool.stake = e.sum(pool.stake, stake.Amount)
		pool.delegators++
		if stake.Credential.CredType == common.CredentialTypeAddrKeyHash &&
			slices.Contains(pool.params.Owners, stake.Credential.Credential) {
			pool.owners = append(pool.owners, stake.Credential.Credential)
			pool.ownerStake = e.sum(pool.ownerStake, stake.Amount)
		}
		ret.pools[stake.Pool] = pool
		active = append(active, entry[common.Credential]{
			stake.Credential,
			record(e.value(stake.Amount), e.value(stake.Pool[:])),
		})
	}
	// The ledger's total active stake is never zero.
	ret.total = max(ret.total, 1)
	ret.encoded = record(
		e.credentialMap(active),
		poolMap(e, ret.pools, func(pool snapShotPool) cbor.RawMessage {
			p := pool.params
			return record(
				e.value(pool.stake),
				e.ratio(pool.stake, ret.total),
				e.owners(pool.owners),
				e.value(pool.ownerStake),
				e.value(p.VrfKeyHash[:]),
				record(),
				e.value(p.Pledge),
				e.value(p.Cost),
				e.unitInterval(p.Margin, "pool margin"),
				e.value(pool.delegators),
				e.credential(p.RewardAccount),
			)
		}),
	)
	return ret
}

func (e *encoder) ratio(num, den uint64) cbor.RawMessage {
	return e.rat(new(big.Rat).SetFrac(
		new(big.Int).SetUint64(num), new(big.Int).SetUint64(den),
	), "stake ratio")
}

// poolDistr encodes the leader distribution, which the ledger takes from the
// set snapshot.
func (e *encoder) poolDistr(s stakeSnapShot) cbor.RawMessage {
	pools := map[common.PoolKeyHash]cbor.RawMessage{}
	for operator, pool := range s.pools {
		if pool.delegators > 0 {
			pools[operator] = record(
				e.ratio(pool.stake, s.total),
				e.value(pool.stake),
				e.value(pool.params.VrfKeyHash[:]),
			)
		}
	}
	return record(
		poolMap(e, pools, func(v cbor.RawMessage) cbor.RawMessage { return v }),
		e.value(s.total),
	)
}

func (e *encoder) nonMyopic(
	likelihoods map[common.PoolKeyHash][]float32,
	rewardPot uint64,
) cbor.RawMessage {
	return record(
		poolMap(e, likelihoods, func(values []float32) cbor.RawMessage {
			items := make([]cbor.RawMessage, len(values))
			for i, v := range values {
				items[i] = binary.BigEndian.AppendUint32([]byte{0xfa}, math.Float32bits(v))
			}
			return list(items)
		}),
		e.value(rewardPot),
	)
}
