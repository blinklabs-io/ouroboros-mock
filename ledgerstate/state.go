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
	"math/big"

	"github.com/blinklabs-io/gouroboros/ledger/common"
	"github.com/blinklabs-io/gouroboros/ledger/conway"
)

// NewEpochState is the typed input for a Conway NewEpochState.
type NewEpochState struct {
	Epoch uint64
	// BlocksMadePrevious and BlocksMadeCurrent count the blocks each pool
	// minted in the previous and the current epoch.
	BlocksMadePrevious map[common.PoolKeyHash]uint64
	BlocksMadeCurrent  map[common.PoolKeyHash]uint64
	Treasury           uint64
	Reserves           uint64
	CertState          CertState
	// UTxOs is the inline UTxO set. A node using UTxO-HD keeps it in a
	// separate tables file and writes an empty map here.
	UTxOs []UTxO
	// Fees is the epoch's accumulated fee pot and Donation the pending
	// treasury donations. The deposit pot is derived from the deposits.
	Fees       uint64
	Donation   uint64
	Governance Governance
	SnapShots  SnapShots
	// RewardPot and Likelihoods are the non-myopic reward estimation data.
	RewardPot   uint64
	Likelihoods map[common.PoolKeyHash][]float32
}

// CertState is the delegation, pool and voting state.
type CertState struct {
	// NetworkId is the network of the future pools' reward accounts.
	NetworkId uint8
	Accounts  []Account
	// Pools are the registered pools. Their delegators, and the delegators of
	// each DRep, are derived from Accounts.
	Pools []Pool
	// FuturePools are re-registrations that take effect next epoch.
	FuturePools []Pool
	// Retiring maps a pool to the epoch in which it retires.
	Retiring          map[common.PoolKeyHash]uint64
	DReps             []DRep
	Committee         []CommitteeAuthorization
	DormantEpochs     uint64
	GenesisDelegation []GenesisDelegation
}

// Account is a registered stake credential.
type Account struct {
	Credential common.Credential
	Rewards    uint64
	Deposit    uint64
	Pool       *common.PoolKeyHash
	DRep       *common.Drep
}

// Pool is a stake pool registration.
type Pool struct {
	Operator      common.PoolKeyHash
	VrfKeyHash    common.Blake2b256
	Pledge        uint64
	Cost          uint64
	Margin        *big.Rat
	RewardAccount common.Credential
	Owners        []common.Blake2b224
	Relays        []common.PoolRelay
	Metadata      *common.PoolMetadata
	// Deposit is not written for FuturePools or snapshot pools.
	Deposit uint64
}

// DRep is a DRep registration.
type DRep struct {
	Credential common.Credential
	Expiry     uint64
	Anchor     *common.GovAnchor
	Deposit    uint64
}

// CommitteeAuthorization is a cold credential's hot key authorization. A nil
// Hot credential records a resignation.
type CommitteeAuthorization struct {
	Cold              common.Credential
	Hot               *common.Credential
	ResignationAnchor *common.GovAnchor
}

// GenesisDelegation is a genesis key's delegate.
type GenesisDelegation struct {
	GenesisKeyHash  common.Blake2b224
	DelegateKeyHash common.Blake2b224
	VrfKeyHash      common.Blake2b256
}

// UTxO is an unspent output. Multi-asset values, inline datums and reference
// scripts are not supported.
type UTxO struct {
	TxId      common.Blake2b256
	Index     uint16
	Address   common.Address
	Amount    uint64
	DatumHash *common.Blake2b256
}

// Governance is the Conway governance state.
type Governance struct {
	Proposals []Proposal
	// Roots are the last enacted actions.
	Roots        ProposalRoots
	Committee    *Committee
	Constitution Constitution
	// CurrentPParams is required. PreviousPParams defaults to it.
	CurrentPParams  *conway.ConwayProtocolParameters
	PreviousPParams *conway.ConwayProtocolParameters
	// DRepStake is the DRep stake distribution of the ratification pulser.
	DRepStake []DRepStake
	// Enacted, Expired and Delayed are the pending ratification result. Each
	// enacted action is applied to the ratified enact state, and a parameter
	// or version change becomes the future parameters. Actions are the
	// pointer types gouroboros decodes. Proposal ids are unique within
	// Proposals and within Enacted.
	Enacted []Proposal
	Expired []common.GovActionId
	Delayed bool
}

// DRepStake is the stake delegated to one DRep.
type DRepStake struct {
	DRep   common.Drep
	Amount uint64
}

// ProposalRoots holds the last enacted action of each purpose.
type ProposalRoots struct {
	ProtocolParameters      *common.GovActionId
	HardFork                *common.GovActionId
	ConstitutionalCommittee *common.GovActionId
	Constitution            *common.GovActionId
}

// Proposal is a governance action and its votes.
type Proposal struct {
	Id             common.GovActionId
	CommitteeVotes []Vote
	DRepVotes      []Vote
	PoolVotes      map[common.PoolKeyHash]common.Vote
	Procedure      conway.ConwayProposalProcedure
	ProposedIn     uint64
	ExpiresAfter   uint64
}

// Vote is a committee or DRep vote.
type Vote struct {
	Voter common.Credential
	Vote  common.Vote
}

// Committee is the constitutional committee.
type Committee struct {
	Members   []CommitteeMember
	Threshold *big.Rat
}

// CommitteeMember is a committee cold credential and its expiry epoch.
type CommitteeMember struct {
	Cold   common.Credential
	Expiry uint64
}

// Constitution is the current constitution. ScriptHash is optional.
type Constitution struct {
	Anchor     common.GovAnchor
	ScriptHash []byte
}

// SnapShots are the mark, set and go stake snapshots and the fee snapshot.
type SnapShots struct {
	Mark SnapShot
	Set  SnapShot
	Go   SnapShot
	Fee  uint64
}

// SnapShot is one stake snapshot. Pool stake, stake ratios, delegator counts
// and self-delegated owner stake are derived from Stake.
type SnapShot struct {
	Stake []Stake
	// Pools defaults to CertState.Pools when nil.
	Pools []Pool
}

// Stake is the stake of one delegating credential.
type Stake struct {
	Credential common.Credential
	Amount     uint64
	Pool       common.PoolKeyHash
}
