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

package conformance

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"

	"github.com/blinklabs-io/gouroboros/cbor"
	"github.com/blinklabs-io/gouroboros/ledger/alonzo"
	"github.com/blinklabs-io/gouroboros/ledger/babbage"
	"github.com/blinklabs-io/gouroboros/ledger/common"
	"github.com/blinklabs-io/gouroboros/ledger/conway"
	"github.com/blinklabs-io/gouroboros/ledger/mary"
	"github.com/blinklabs-io/gouroboros/ledger/shelley"
	"github.com/blinklabs-io/gouroboros/protocol/localstatequery"
	mockledger "github.com/blinklabs-io/ouroboros-mock/ledger"
)

// ParsedUtxo contains a UTxO parsed from test vectors.
// It stores the full TransactionOutput for proper validation.
type ParsedUtxo struct {
	TxHash []byte
	Index  uint32
	// Output is the decoded transaction output (e.g., BabbageTransactionOutput)
	Output common.TransactionOutput
}

// ParsedInitialState contains the extracted state from a test vector's initial_state.
type ParsedInitialState struct {
	// CurrentEpoch is the epoch number at the start of the test.
	CurrentEpoch uint64

	// Utxos maps UtxoId (as "txHash#index") to the UTxO output.
	Utxos map[string]ParsedUtxo

	// StakeRegistrations tracks which stake credentials are registered.
	// Deprecated: use StakeRegistrationsByCredential when credential type
	// matters.
	StakeRegistrations map[common.Blake2b224]bool

	// StakeRegistrationsByCredential tracks registrations by full stake
	// credential identity.
	StakeRegistrationsByCredential map[mockledger.RewardAccountKey]bool

	// RewardAccounts maps stake credentials to their reward balances.
	// Deprecated: use RewardAccountBalances when credential type matters.
	RewardAccounts map[common.Blake2b224]uint64

	// RewardAccountBalances maps full credential identities to reward balances.
	RewardAccountBalances map[mockledger.RewardAccountKey]uint64

	// StakeCredentialDeposits maps registered stake credentials to their
	// original registration deposits. Missing entries mean that the original
	// deposit is unknown and must not be replaced with the current protocol
	// parameter value.
	StakeCredentialDeposits map[mockledger.RewardAccountKey]uint64

	// PoolRegistrations tracks which pools are registered (by pool key hash).
	PoolRegistrations map[common.Blake2b224]bool

	// PoolRewardAccounts maps pools to reward-account credentials used for
	// post-bootstrap default votes.
	PoolRewardAccounts map[common.PoolKeyHash]mockledger.RewardAccountKey

	// PoolDelegationsByCredential maps stake credentials to delegated pools.
	PoolDelegationsByCredential map[mockledger.RewardAccountKey]common.PoolKeyHash

	// CommitteeMembers contains the current constitutional committee (cold key -> expiry).
	CommitteeMembers map[common.Blake2b224]uint64

	// CommitteeMembersByCredential preserves the full cold credential identity.
	CommitteeMembersByCredential map[mockledger.RewardAccountKey]uint64

	// CommitteeThreshold is the committee's required approval fraction. It is
	// nil when the state carries no committee.
	CommitteeThreshold *big.Rat

	// Treasury is the treasury balance in lovelace.
	Treasury uint64

	// DRepRegistrations contains registered DReps (credential hash).
	DRepRegistrations []common.Blake2b224

	// DRepDeposits holds the deposit recorded against each DRep's
	// registration, as carried by the vector's DRepState (deposit is the
	// third field of the ledger's DRepState record). A credential absent
	// from this map is a registration whose recorded deposit the vector did
	// not supply, which is not the same as a recorded deposit of zero.
	DRepDeposits map[mockledger.RewardAccountKey]uint64

	// DRepRegistrationsByCredential and DRepExpiries retain voter eligibility
	// without conflating key and script credentials.
	DRepRegistrationsByCredential map[mockledger.RewardAccountKey]bool
	DRepExpiries                  map[mockledger.RewardAccountKey]uint64

	// DRepDelegations maps stake credentials to their delegated DRep, including
	// the special always-abstain and always-no-confidence DReps.
	// Deprecated: use DRepDelegationsByCredential when credential type matters.
	DRepDelegations map[common.Blake2b224]common.Drep

	// DRepDelegationsByCredential maps full stake credential identities to
	// their delegated DRep.
	DRepDelegationsByCredential map[mockledger.RewardAccountKey]common.Drep

	// HotKeyAuthorizations maps cold keys to hot keys for committee members.
	HotKeyAuthorizations map[common.Blake2b224]common.Blake2b224

	// HotKeyAuthorizationsByCredential preserves both cold and hot credential
	// types.
	HotKeyAuthorizationsByCredential map[mockledger.RewardAccountKey]common.Credential

	// CommitteeResignations tracks current or pending-proposal committee
	// credentials whose authorization state is a resignation.
	CommitteeResignations map[mockledger.RewardAccountKey]bool

	// Proposals maps GovActionId (as "txHash#index") to proposal info.
	Proposals map[string]GovActionInfo

	// ProposalRoots tracks the last enacted proposal for each governance purpose.
	ProposalRoots ProposalRoots

	// Constitution contains the current constitution if present.
	Constitution *ConstitutionInfo

	// PParamsHash is the hash of the current protocol parameters.
	PParamsHash []byte

	// CostModels maps Plutus version to cost model array.
	CostModels map[uint][]int64
}

// GovActionInfo contains metadata about a governance proposal.
type GovActionInfo struct {
	ActionType      common.GovActionType
	ExpiresAfter    uint64
	SubmittedEpoch  uint64
	RatifiedEpoch   *uint64
	ParentActionId  *string
	Votes           map[string]uint8                     // "voterType:credHash" -> vote (0=No, 1=Yes, 2=Abstain)
	Deposit         uint64                               // Proposal deposit contributing to active voting stake
	ReturnAccount   *mockledger.RewardAccountKey         // Credential receiving the returned proposal deposit
	RemovedMembers  map[mockledger.RewardAccountKey]bool // For UpdateCommittee: cold credentials to remove
	ProposedMembers map[common.Blake2b224]uint64         // For UpdateCommittee: cold key -> expiry
	// ProposedMembersByCredential preserves the full cold credential identity.
	ProposedMembersByCredential map[mockledger.RewardAccountKey]uint64
	// ProposedThreshold is the committee approval fraction an UpdateCommittee
	// action installs.
	ProposedThreshold *big.Rat
	// Withdrawals maps TreasuryWithdrawal recipients to lovelace.
	Withdrawals     map[mockledger.RewardAccountKey]uint64
	ProtocolVersion *ProtocolVersionInfo                  // For HardFork
	PolicyHash      []byte                                // For NewConstitution
	ParameterUpdate *conway.ConwayProtocolParameterUpdate // For ParameterChange
}

// ProtocolVersionInfo contains protocol version for HardFork proposals.
type ProtocolVersionInfo struct {
	Major uint
	Minor uint
}

// ProposalRoots tracks the last enacted proposal for each governance purpose.
type ProposalRoots struct {
	ProtocolParameters      *string // GovActionId for last enacted ParameterChange
	HardFork                *string // GovActionId for last enacted HardFork
	ConstitutionalCommittee *string // GovActionId for last enacted NoConfidence/UpdateCommittee
	Constitution            *string // GovActionId for last enacted NewConstitution
}

// ConstitutionInfo contains constitution details.
type ConstitutionInfo struct {
	AnchorURL  string
	AnchorHash []byte
	PolicyHash []byte
}

// stakeCredential is used for CBOR decoding of credentials.
type stakeCredential struct {
	cbor.StructAsArray
	Type uint64
	Hash common.Blake2b224
}

// ParseInitialState extracts state from a test vector's InitialState field.
func ParseInitialState(raw cbor.RawMessage) (*ParsedInitialState, error) {
	var initialState []cbor.RawMessage
	if _, err := cbor.Decode(raw, &initialState); err != nil {
		return nil, fmt.Errorf("failed to decode initial_state: %w", err)
	}
	if len(initialState) < 4 {
		return nil, errors.New("unexpected initial_state shape")
	}
	// Blueprint states are LedgerState values wrapped by vector.go into the
	// seven-field NewEpochState shape. Legacy vectors carry a configuration
	// value in this position, while the Blueprint wrapper carries the empty
	// blocks-made map.
	isBlueprint := len(initialState) == 7 && bytes.Equal(
		initialState[1], cbor.RawMessage{0x80},
	)
	stateArr := make([]any, 0)
	if !isBlueprint {
		var v cbor.Value
		if _, err := cbor.Decode(raw, &v); err != nil {
			return nil, fmt.Errorf("failed to decode initial_state: %w", err)
		}
		var ok bool
		stateArr, ok = v.Value().([]any)
		if !ok || len(stateArr) < 4 {
			return nil, errors.New("unexpected initial_state shape")
		}
	}

	state := &ParsedInitialState{
		Utxos:              make(map[string]ParsedUtxo),
		StakeRegistrations: make(map[common.Blake2b224]bool),
		StakeRegistrationsByCredential: make(
			map[mockledger.RewardAccountKey]bool,
		),
		RewardAccounts:        make(map[common.Blake2b224]uint64),
		RewardAccountBalances: make(map[mockledger.RewardAccountKey]uint64),
		StakeCredentialDeposits: make(
			map[mockledger.RewardAccountKey]uint64,
		),
		PoolRegistrations: make(map[common.Blake2b224]bool),
		PoolRewardAccounts: make(
			map[common.PoolKeyHash]mockledger.RewardAccountKey,
		),
		PoolDelegationsByCredential: make(
			map[mockledger.RewardAccountKey]common.PoolKeyHash,
		),
		CommitteeMembers: make(map[common.Blake2b224]uint64),
		CommitteeMembersByCredential: make(
			map[mockledger.RewardAccountKey]uint64,
		),
		DRepDeposits: make(map[mockledger.RewardAccountKey]uint64),
		DRepRegistrationsByCredential: make(
			map[mockledger.RewardAccountKey]bool,
		),
		DRepExpiries:    make(map[mockledger.RewardAccountKey]uint64),
		DRepDelegations: make(map[common.Blake2b224]common.Drep),
		DRepDelegationsByCredential: make(
			map[mockledger.RewardAccountKey]common.Drep,
		),
		HotKeyAuthorizations: make(map[common.Blake2b224]common.Blake2b224),
		HotKeyAuthorizationsByCredential: make(
			map[mockledger.RewardAccountKey]common.Credential,
		),
		CommitteeResignations: make(
			map[mockledger.RewardAccountKey]bool,
		),
		Proposals:  make(map[string]GovActionInfo),
		CostModels: make(map[uint][]int64),
	}

	// Extract current epoch without materializing the complete state. Blueprint
	// vectors can contain very large reference-script outputs.
	if _, err := cbor.Decode(initialState[0], &state.CurrentEpoch); err != nil {
		return nil, fmt.Errorf("failed to decode current epoch: %w", err)
	}
	if !isBlueprint {
		bes, ok := stateArr[3].([]any)
		if !ok || len(bes) < 2 {
			return nil, errors.New("unexpected begin_epoch_state shape")
		}
		ls, ok := bes[1].([]any)
		if !ok || len(ls) < 2 {
			return nil, errors.New("unexpected ledger_state shape")
		}
		if err := parseCertState(state, ls[0]); err != nil {
			return nil, fmt.Errorf("failed to parse cert_state: %w", err)
		}
		if err := parseUtxoState(state, ls[1]); err != nil {
			return nil, fmt.Errorf("failed to parse utxo_state: %w", err)
		}
		state.PParamsHash = extractPParamsHash(ls)
	}

	// Parse the structural fields through raw CBOR slices. Decoding the full
	// state into cbor.Value recurses through reference scripts and can overflow
	// the Go stack on otherwise valid Blueprint vectors.
	ls, err := rawLedgerState(raw)
	if err != nil {
		return nil, err
	}
	// The non-UTxO portions of the Blueprint ledger state are small enough to
	// decode into cbor.Value. Keep this separate from the UTxO map: reference
	// scripts in that map are what make whole-state decoding unsafe.
	var certState []cbor.RawMessage
	if _, err := cbor.Decode(ls[0], &certState); err == nil &&
		len(certState) > 1 {
		var poolState cbor.Value
		if _, err := cbor.Decode(certState[1], &poolState); err == nil {
			_ = parsePoolState(state, poolState.Value())
		}
	}
	var utxoState []cbor.RawMessage
	if _, err := cbor.Decode(ls[1], &utxoState); err == nil {
		if len(utxoState) > 1 {
			var pparams cbor.Value
			if _, err := cbor.Decode(utxoState[1], &pparams); err == nil {
				_ = parseCostModels(state, pparams.Value())
			}
		}
		if len(utxoState) > 3 {
			var govState []cbor.RawMessage
			if _, err := cbor.Decode(utxoState[3], &govState); err == nil &&
				len(govState) > 2 {
				// The node's gov state carries the current parameters inline.
				if len(govState) > 3 {
					var pparams conway.ConwayProtocolParameters
					if _, err := cbor.Decode(govState[3], &pparams); err == nil {
						for version, costs := range pparams.CostModels {
							state.CostModels[version] = costs
						}
					}
				}
				var proposals cbor.Value
				if _, err := cbor.Decode(govState[0], &proposals); err == nil {
					_ = parseProposals(state, proposals.Value())
				}
				var constitution cbor.Value
				if _, err := cbor.Decode(govState[2], &constitution); err == nil {
					_ = parseConstitution(state, constitution.Value())
				}
			}
		}
	}

	// Parse UTxOs from raw CBOR using typed decoders (like gouroboros)
	// This is more reliable than the generic parseUtxos approach
	utxos, err := parseUtxosFromRawCBOR(raw)
	if err == nil && len(utxos) > 0 {
		// Fully replace UTxOs to avoid stale entries from generic parsing
		state.Utxos = utxos
	}

	state.Treasury = parseTreasuryFromRawCBOR(raw)

	// Parse committee members from raw CBOR using typed decoders
	// This avoids the circular pointer issue with cbor.Value
	// Non-fatal: some vectors don't have committee data
	_ = parseCommitteeFromRawCBOR(state, raw)

	// Credential and governance maps use array keys, which cannot be represented
	// directly as Go interface-map keys. Decode those maps through comparable
	// typed keys so their full credential identity and documented field offsets
	// are preserved.
	_ = parseCertStateFromRawCBOR(state, raw)
	_ = parseProposalsFromRawCBOR(state, raw)

	// Extract pparams hash from gov_state (search in ledger_state)
	if hash := extractPParamsHashFromRawCBOR(ls); len(hash) > 0 {
		state.PParamsHash = hash
	}

	return state, nil
}

func rawLedgerState(
	raw cbor.RawMessage,
) ([]cbor.RawMessage, error) {
	var initialState []cbor.RawMessage
	if _, err := cbor.Decode(raw, &initialState); err != nil {
		return nil, fmt.Errorf("failed to decode initial_state: %w", err)
	}
	if len(initialState) < 4 {
		return nil, errors.New("initial_state array too short")
	}
	var beginEpochState []cbor.RawMessage
	if _, err := cbor.Decode(initialState[3], &beginEpochState); err != nil {
		return nil, fmt.Errorf("failed to decode begin_epoch_state: %w", err)
	}
	if len(beginEpochState) < 2 {
		return nil, errors.New("begin_epoch_state array too short")
	}
	var ledgerState []cbor.RawMessage
	if _, err := cbor.Decode(beginEpochState[1], &ledgerState); err != nil {
		return nil, fmt.Errorf("failed to decode ledger_state: %w", err)
	}
	if len(ledgerState) < 2 {
		return nil, errors.New("ledger_state array too short")
	}
	return ledgerState, nil
}

func parseCertStateFromRawCBOR(
	state *ParsedInitialState,
	raw cbor.RawMessage,
) error {
	ledgerState, err := rawLedgerState(raw)
	if err != nil {
		return err
	}
	var certState []cbor.RawMessage
	if _, err := cbor.Decode(ledgerState[0], &certState); err != nil {
		return fmt.Errorf("failed to decode cert_state: %w", err)
	}
	if len(certState) < 3 {
		return errors.New("cert_state array too short")
	}
	var votingState []cbor.RawMessage
	if _, err := cbor.Decode(certState[0], &votingState); err == nil &&
		len(votingState) >= 2 {
		if dreps, ok := decodeCredentialMapFromRawCBOR(votingState[0]); ok {
			state.DRepRegistrations = state.DRepRegistrations[:0]
			clear(state.DRepRegistrationsByCredential)
			clear(state.DRepDeposits)
			clear(state.DRepExpiries)
			_ = parseVotingState(state, []any{dreps, nil})
		}
		if authorizations, ok := decodeCredentialMapFromRawCBOR(votingState[1]); ok {
			clear(state.HotKeyAuthorizations)
			clear(state.HotKeyAuthorizationsByCredential)
			clear(state.CommitteeResignations)
			_ = parseVotingState(state, []any{nil, authorizations})
		}
	}
	var delegationState []cbor.RawMessage
	if _, err := cbor.Decode(certState[2], &delegationState); err == nil &&
		len(delegationState) > 0 {
		unifiedMapRaw := delegationState[0]
		var wrapper []cbor.RawMessage
		if _, err := cbor.Decode(unifiedMapRaw, &wrapper); err == nil &&
			len(wrapper) > 0 {
			unifiedMapRaw = wrapper[0]
		}
		if delegations, ok := decodeCredentialMapFromRawCBOR(unifiedMapRaw); ok {
			clear(state.StakeRegistrations)
			clear(state.StakeRegistrationsByCredential)
			clear(state.RewardAccounts)
			clear(state.RewardAccountBalances)
			clear(state.StakeCredentialDeposits)
			clear(state.PoolDelegationsByCredential)
			clear(state.DRepDelegations)
			clear(state.DRepDelegationsByCredential)
			_ = parseDelegationState(state, []any{delegations})
		}
	}
	return nil
}

func decodeCredentialMapFromRawCBOR(
	raw cbor.RawMessage,
) (map[any]any, bool) {
	result := make(map[any]any)
	var entries map[stakeCredential]cbor.RawMessage
	if _, err := cbor.Decode(raw, &entries); err != nil {
		return nil, false
	}
	for credential, valueRaw := range entries {
		var value cbor.Value
		if _, err := cbor.Decode(valueRaw, &value); err != nil {
			return nil, false
		}
		result[credential] = value.Value()
	}
	return result, true
}

type rawGovActionID struct {
	cbor.StructAsArray
	TxID  common.Blake2b256
	Index uint64
}

//nolint:nilerr // Optional governance encodings remain non-fatal for compatibility.
func parseProposalsFromRawCBOR(
	state *ParsedInitialState,
	raw cbor.RawMessage,
) error {
	ledgerState, err := rawLedgerState(raw)
	if err != nil {
		return err
	}
	var utxoState []cbor.RawMessage
	if _, err := cbor.Decode(ledgerState[1], &utxoState); err != nil ||
		len(utxoState) < 4 {
		return nil
	}
	var govState []cbor.RawMessage
	if _, err := cbor.Decode(utxoState[3], &govState); err != nil ||
		len(govState) == 0 {
		return nil
	}
	var proposalsState []cbor.RawMessage
	if _, err := cbor.Decode(govState[0], &proposalsState); err != nil ||
		len(proposalsState) == 0 {
		return nil
	}
	// Current Blueprint vectors encode proposals as a canonical list of complete
	// proposal records inside the proposal state. The older map-shaped
	// representation is retained below for compatibility.
	for _, candidate := range proposalsState {
		var pairs [][]cbor.RawMessage
		if _, err := cbor.Decode(candidate, &pairs); err != nil {
			continue
		}
		for _, pair := range pairs {
			if len(pair) != 2 && len(pair) < 7 {
				continue
			}
			proposalRaw := pair[1]
			idRaw := pair[0]
			if len(pair) >= 7 {
				idRaw = pair[0]
				// The canonical proposal-list form stores the complete proposal
				// record, whose first field is its governance action ID.
				var encoded []cbor.RawMessage
				encoded = append(encoded, pair...)
				proposalRaw, _ = cbor.Encode(encoded)
			}
			var id rawGovActionID
			if _, err := cbor.Decode(idRaw, &id); err != nil {
				var idParts []cbor.RawMessage
				if _, err := cbor.Decode(idRaw, &idParts); err != nil ||
					len(idParts) != 2 {
					continue
				}
				var hash []byte
				if _, err := cbor.Decode(idParts[0], &hash); err != nil ||
					len(hash) != len(id.TxID) {
					continue
				}
				copy(id.TxID[:], hash)
				if _, err := cbor.Decode(idParts[1], &id.Index); err != nil {
					continue
				}
			}
			if info, ok := parseProposalInfoFromRawCBOR(proposalRaw); ok {
				state.Proposals[fmt.Sprintf(
					"%s#%d",
					hex.EncodeToString(id.TxID[:]),
					id.Index,
				)] = info
			}
		}
	}
	proposalsRaw := proposalsState[0]
	var nested []cbor.RawMessage
	if _, err := cbor.Decode(proposalsRaw, &nested); err == nil &&
		len(nested) >= 4 {
		proposalsRaw = nested[0]
	}
	var proposals map[rawGovActionID]cbor.RawMessage
	if _, err := cbor.Decode(proposalsRaw, &proposals); err != nil {
		return nil
	}
	for id, proposalRaw := range proposals {
		info, ok := parseProposalInfoFromRawCBOR(proposalRaw)
		if !ok {
			continue
		}
		state.Proposals[fmt.Sprintf(
			"%s#%d",
			hex.EncodeToString(id.TxID[:]),
			id.Index,
		)] = info
	}
	return nil
}

func parseProposalInfoFromRawCBOR(
	raw cbor.RawMessage,
) (GovActionInfo, bool) {
	var proposalRaw []cbor.RawMessage
	if _, err := cbor.Decode(raw, &proposalRaw); err != nil ||
		len(proposalRaw) < 7 {
		return GovActionInfo{}, false
	}
	var proposalValue cbor.Value
	if _, err := cbor.Decode(raw, &proposalValue); err != nil {
		return GovActionInfo{}, false
	}
	proposal, ok := proposalValue.Value().([]any)
	if !ok || len(proposal) < 7 {
		return GovActionInfo{}, false
	}
	if votes, ok := decodeCredentialMapFromRawCBOR(proposalRaw[1]); ok {
		proposal[1] = votes
	}
	if votes, ok := decodeCredentialMapFromRawCBOR(proposalRaw[2]); ok {
		proposal[2] = votes
	}
	info := extractProposalInfo(proposal)
	var procedure []cbor.RawMessage
	if _, err := cbor.Decode(proposalRaw[4], &procedure); err != nil ||
		len(procedure) < 3 {
		return info, true
	}
	var action []cbor.RawMessage
	if _, err := cbor.Decode(procedure[2], &action); err != nil ||
		len(action) < 2 {
		return info, true
	}
	var actionType uint64
	if _, err := cbor.Decode(action[0], &actionType); err != nil {
		return info, true
	}
	if actionType == uint64(common.GovActionTypeHardForkInitiation) &&
		len(action) >= 3 {
		var version []uint64
		if _, err := cbor.Decode(action[2], &version); err == nil &&
			len(version) >= 2 {
			info.ProtocolVersion = &ProtocolVersionInfo{
				Major: uint(version[0]),
				Minor: uint(version[1]),
			}
		}
		return info, true
	}
	if actionType != uint64(common.GovActionTypeUpdateCommittee) ||
		len(action) < 4 {
		return info, true
	}
	var members map[stakeCredential]uint64
	if _, err := cbor.Decode(action[3], &members); err == nil {
		clear(info.ProposedMembersByCredential)
		for credential, expiry := range members {
			info.ProposedMembersByCredential[mockledger.RewardAccountKey{
				CredType:   uint(credential.Type),
				Credential: credential.Hash,
			}] = expiry
		}
		info.ProposedMembers = committeeMembersByHash(
			info.ProposedMembersByCredential,
		)
	}
	return info, true
}

// parseTreasuryFromRawCBOR reads the treasury from the begin-epoch AccountState,
// which is [treasury, reserves]. It returns zero when the state carries none.
func parseTreasuryFromRawCBOR(raw cbor.RawMessage) uint64 {
	var initialState []cbor.RawMessage
	if _, err := cbor.Decode(raw, &initialState); err != nil ||
		len(initialState) < 4 {
		return 0
	}
	var beginEpochState []cbor.RawMessage
	if _, err := cbor.Decode(initialState[3], &beginEpochState); err != nil ||
		len(beginEpochState) < 1 {
		return 0
	}
	var account []uint64
	if _, err := cbor.Decode(beginEpochState[0], &account); err != nil ||
		len(account) < 1 {
		return 0
	}
	return account[0]
}

// parseCommitteeFromRawCBOR parses committee members from raw CBOR using typed decoders.
// This follows the same approach as gouroboros conformance tests to avoid circular pointer issues.
func parseCommitteeFromRawCBOR(
	state *ParsedInitialState,
	raw cbor.RawMessage,
) error {
	ledgerState, err := rawLedgerState(raw)
	if err != nil {
		return err
	}
	// ledgerState[1] = utxo_state
	var utxoState []cbor.RawMessage
	if _, err := cbor.Decode(ledgerState[1], &utxoState); err != nil {
		return fmt.Errorf("failed to decode utxo_state: %w", err)
	}
	if len(utxoState) < 4 {
		return errors.New("utxo_state array too short for gov_state")
	}

	// utxoState[3] = gov_state
	var govState []cbor.RawMessage
	if _, err := cbor.Decode(utxoState[3], &govState); err != nil {
		return fmt.Errorf("failed to decode gov_state: %w", err)
	}
	if len(govState) < 2 {
		return errors.New("gov_state array too short for committee")
	}

	// govState[1] = committee array [[members_map, quorum]]
	var committeeArr []cbor.RawMessage
	if _, err := cbor.Decode(govState[1], &committeeArr); err != nil {
		return fmt.Errorf("failed to decode committee: %w", err)
	}
	if len(committeeArr) < 1 {
		return errors.New("committee array too short")
	}

	// committeeArr[0] = [members_map, quorum]
	var committeeData []cbor.RawMessage
	if _, err := cbor.Decode(committeeArr[0], &committeeData); err != nil {
		return fmt.Errorf("failed to decode committee data: %w", err)
	}
	if len(committeeData) < 1 {
		return errors.New("committee data array too short")
	}

	// committeeData[1] = approval threshold
	if len(committeeData) > 1 {
		var threshold cbor.Rat
		if _, err := cbor.Decode(committeeData[1], &threshold); err == nil {
			state.CommitteeThreshold = threshold.Rat
		}
	}

	// committeeData[0] = map of cold credentials -> expiry epoch
	var members map[stakeCredential]uint64
	if _, err := cbor.Decode(committeeData[0], &members); err != nil {
		return fmt.Errorf("failed to decode committee members: %w", err)
	}

	for cred, expiryEpoch := range members {
		credentialKey := mockledger.RewardAccountKey{
			CredType:   uint(cred.Type),
			Credential: cred.Hash,
		}
		state.CommitteeMembersByCredential[credentialKey] = expiryEpoch
	}
	state.CommitteeMembers = committeeMembersByHash(
		state.CommitteeMembersByCredential,
	)

	return nil
}

// parseUtxosFromRawCBOR parses UTxOs from raw CBOR using typed decoders.
// This follows the same approach as gouroboros conformance tests for reliable decoding.
func parseUtxosFromRawCBOR(raw cbor.RawMessage) (map[string]ParsedUtxo, error) {
	result := make(map[string]ParsedUtxo)

	// Decode the top-level array
	var arr []cbor.RawMessage
	if _, err := cbor.Decode(raw, &arr); err != nil {
		return result, fmt.Errorf("failed to decode initial_state: %w", err)
	}
	if len(arr) < 4 {
		return result, errors.New("initial_state array too short")
	}

	// arr[3] = begin_epoch_state
	var bes []cbor.RawMessage
	if _, err := cbor.Decode(arr[3], &bes); err != nil {
		return result, fmt.Errorf("failed to decode begin_epoch_state: %w", err)
	}
	if len(bes) < 2 {
		return result, errors.New("begin_epoch_state array too short")
	}

	// bes[1] = begin_ledger_state
	var bls []cbor.RawMessage
	if _, err := cbor.Decode(bes[1], &bls); err != nil {
		return result, fmt.Errorf(
			"failed to decode begin_ledger_state: %w",
			err,
		)
	}
	if len(bls) < 2 {
		return result, errors.New("begin_ledger_state array too short")
	}

	// bls[1] = utxo_state
	var utxoState []cbor.RawMessage
	if _, err := cbor.Decode(bls[1], &utxoState); err != nil {
		return result, fmt.Errorf("failed to decode utxo_state: %w", err)
	}
	if len(utxoState) < 1 {
		return result, errors.New("utxo_state array too short")
	}

	// Try to decode UTxOs from each element in utxoState
	for _, utxoData := range utxoState {
		// Blueprint ledger states encode the Shelley-era UTxO map as packed
		// byte-string keys and CBOR byte-string values. Keep this path typed so
		// reference scripts are never materialized as cbor.Value trees.
		var packedUtxos map[cbor.ByteString]cbor.ByteString
		if _, err := cbor.Decode(utxoData, &packedUtxos); err == nil &&
			len(packedUtxos) > 0 {
			for packedID, outputCBOR := range packedUtxos {
				id := packedID.Bytes()
				if len(id) != 34 {
					continue
				}
				output, ok := decodeCompactTransactionOutput(outputCBOR.Bytes())
				if !ok {
					continue
				}
				txHashCopy := append([]byte(nil), id[:32]...)
				index := binary.LittleEndian.Uint16(id[32:])
				result[fmt.Sprintf("%x#%d", txHashCopy, index)] = ParsedUtxo{
					TxHash: txHashCopy,
					Index:  uint32(index),
					Output: output,
				}
			}
			continue
		}

		// Try direct map[UtxoId]BabbageTransactionOutput format
		var utxosMapDirect map[localstatequery.UtxoId]babbage.BabbageTransactionOutput
		if _, err := cbor.Decode(utxoData, &utxosMapDirect); err == nil &&
			len(utxosMapDirect) > 0 {
			for utxoId, output := range utxosMapDirect {
				key := fmt.Sprintf("%x#%d", utxoId.Hash[:], utxoId.Idx)
				outputCopy := output // Copy to avoid pointer issues
				// Copy hash to avoid aliasing the underlying array
				txHashCopy := append([]byte(nil), utxoId.Hash[:]...)
				result[key] = ParsedUtxo{
					TxHash: txHashCopy,
					//nolint:gosec // idx from trusted CBOR test data
					Index:  uint32(utxoId.Idx),
					Output: &outputCopy,
				}
			}
			continue
		}

		// Try array of [UtxoId, Output] pairs
		var utxoPairs [][]cbor.RawMessage
		if _, err := cbor.Decode(utxoData, &utxoPairs); err == nil &&
			len(utxoPairs) > 0 {
			for _, pair := range utxoPairs {
				if len(pair) != 2 {
					continue
				}
				var utxoId localstatequery.UtxoId
				if _, err := cbor.Decode(pair[0], &utxoId); err != nil {
					continue
				}
				var output babbage.BabbageTransactionOutput
				if _, err := cbor.Decode(pair[1], &output); err != nil {
					continue
				}
				key := fmt.Sprintf("%x#%d", utxoId.Hash[:], utxoId.Idx)
				// Copy hash to avoid aliasing the underlying array
				txHashCopy := append([]byte(nil), utxoId.Hash[:]...)
				// Copy output to avoid pointer aliasing across iterations
				outputCopy := output
				result[key] = ParsedUtxo{
					TxHash: txHashCopy,
					//nolint:gosec // idx from trusted CBOR test data
					Index:  uint32(utxoId.Idx),
					Output: &outputCopy,
				}
			}
			continue
		}

		// Try map with string keys (hex-encoded hashes)
		var utxosMapString map[string]babbage.BabbageTransactionOutput
		if _, err := cbor.Decode(utxoData, &utxosMapString); err == nil &&
			len(utxosMapString) > 0 {
			for key, output := range utxosMapString {
				parts := strings.Split(key, "#")
				if len(parts) != 2 {
					continue
				}
				hashBytes, err := hex.DecodeString(parts[0])
				if err != nil {
					continue
				}
				idx, err := strconv.ParseUint(parts[1], 10, 32)
				if err != nil {
					continue
				}
				outputCopy := output
				result[key] = ParsedUtxo{
					TxHash: hashBytes,
					Index:  uint32(idx),
					Output: &outputCopy,
				}
			}
			continue
		}
	}
	return result, nil
}

// decodeCompactTransactionOutput decodes the MemPack representation used for
// the Blueprint UTxO map: a compact address followed by a tagged variable
// length coin. The address is self-delimiting, so try prefixes rather than
// assuming a fixed Shelley address size (Byron addresses are variable-sized).
func decodeCompactTransactionOutput(
	raw []byte,
) (common.TransactionOutput, bool) {
	// Tags 0 and 1 are the compact-address forms (without and with a datum
	// hash). The trailing datum hash is not needed for UTxO identity or the
	// current state-provider contract, so the shared address/value decoder can
	// safely ignore it after decoding the compact coin.
	if len(raw) < 3 {
		return nil, false
	}
	if raw[0] == 2 || raw[0] == 3 {
		return decodeCompactAdaOnlyOutput(raw)
	}
	if raw[0] != 0 && raw[0] != 1 && raw[0] != 4 && raw[0] != 5 {
		return nil, false
	}
	addressLen := int(raw[1])
	if addressLen == 0 || 2+addressLen >= len(raw) {
		return nil, false
	}
	address, err := common.NewAddressFromBytes(raw[2 : 2+addressLen])
	if err != nil {
		return nil, false
	}
	coin, valueEnd, ok := decodeCompactValueCoinWithEnd(raw[2+addressLen:])
	if !ok {
		return nil, false
	}
	if raw[0] == 5 {
		// Tag 5 carries the full MemPack Datum and AlonzoScript values.
		// Preserve the reference script as a typed ScriptRef: validation uses
		// its hash to match reference-script witnesses.
		offset := 2 + addressLen + valueEnd
		_, datumEnd, ok := decodeMempackDatumBytes(raw[offset:])
		if !ok {
			return nil, false
		}
		script, scriptType, scriptEnd, ok := decodeMempackScriptBytes(
			raw[offset+datumEnd:],
		)
		if !ok || offset+datumEnd+scriptEnd != len(raw) {
			return nil, false
		}
		return canonicalizeCompactOutput(&babbage.BabbageTransactionOutput{
			OutputAddress:  address,
			OutputAmount:   mary.MaryTransactionOutputValue{Amount: coin},
			TxOutScriptRef: &common.ScriptRef{Type: scriptType, Script: script},
		})
	}
	if raw[0] == 1 && valueEnd+32 <= len(raw)-(2+addressLen) {
		datumHash := common.Blake2b256(
			raw[2+addressLen+valueEnd : 2+addressLen+valueEnd+32],
		)
		return canonicalizeCompactOutput(&alonzo.AlonzoTransactionOutput{
			OutputAddress:   address,
			OutputAmount:    mary.MaryTransactionOutputValue{Amount: coin},
			OutputDatumHash: &datumHash,
		})
	}
	return canonicalizeCompactOutput(&shelley.ShelleyTransactionOutput{
		OutputAddress: address,
		OutputAmount:  coin,
	})
}

// canonicalizeCompactOutput attaches the canonical ledger CBOR to an output
// decoded from Blueprint's compact MemPack representation. Compact MemPack is
// only a state-file encoding; callers of TransactionOutput.Cbor need the
// ordinary era output encoding used by the ledger and blob stores.
func canonicalizeCompactOutput(
	output common.TransactionOutput,
) (common.TransactionOutput, bool) {
	encoded, err := cbor.Encode(output)
	if err != nil {
		return nil, false
	}
	switch value := output.(type) {
	case *shelley.ShelleyTransactionOutput:
		value.SetCbor(encoded)
	case *alonzo.AlonzoTransactionOutput:
		value.SetCbor(encoded)
	case *babbage.BabbageTransactionOutput:
		value.SetCbor(encoded)
	default:
		return nil, false
	}
	return output, true
}

//nolint:gosec // bounds are checked before each compact-length conversion.
func decodeMempackDatumBytes(raw []byte) ([]byte, int, bool) {
	if len(raw) < 1 {
		return nil, 0, false
	}
	switch raw[0] {
	case 0:
		return nil, 1, true
	case 1:
		if len(raw) < 33 {
			return nil, 0, false
		}
		return raw[1:33], 33, true
	case 2:
		length, consumed, parseOK := decodeMempackVarLen(raw[1:])
		end, ok := compactSliceEnd(1+consumed, length, len(raw))
		if !parseOK || !ok {
			return nil, 0, false
		}
		return raw[1+consumed : end], end, true
	default:
		return nil, 0, false
	}
}

//nolint:gosec // bounds are checked before each compact-length conversion.
func decodeMempackScriptBytes(raw []byte) (common.Script, uint, int, bool) {
	if len(raw) < 1 {
		return nil, 0, 0, false
	}
	if raw[0] == 0 {
		length, consumed, parseOK := decodeMempackVarLen(raw[1:])
		end, ok := compactSliceEnd(1+consumed, length, len(raw))
		if !parseOK || !ok {
			return nil, 0, 0, false
		}
		var script common.NativeScript
		scriptBytes := raw[1+consumed : end]
		if _, err := cbor.Decode(scriptBytes, &script); err != nil {
			return nil, 0, 0, false
		}
		return script, common.ScriptRefTypeNativeScript, end, true
	}
	if raw[0] != 1 || len(raw) < 2 {
		return nil, 0, 0, false
	}
	version, versionBytes, ok := decodeMempackVarLen(raw[1:])
	if !ok || version > 2 {
		return nil, 0, 0, false
	}
	length, lengthBytes, parseOK := decodeMempackVarLen(raw[1+versionBytes:])
	end, ok := compactSliceEnd(1+versionBytes+lengthBytes, length, len(raw))
	if !parseOK || !ok {
		return nil, 0, 0, false
	}
	scriptBytes := raw[1+versionBytes+lengthBytes : end]
	var script common.Script
	switch version {
	case 0:
		script = common.PlutusV1Script(scriptBytes)
	case 1:
		script = common.PlutusV2Script(scriptBytes)
	case 2:
		script = common.PlutusV3Script(scriptBytes)
	}
	return script, uint(version) + 1, end, true
}

//nolint:gosec // this helper checks the uint64 length against the slice limit.
func compactSliceEnd(offset int, length uint64, limit int) (int, bool) {
	if offset < 0 || offset > limit || length > uint64(limit-offset) {
		return 0, false
	}
	end := offset + int(length) //nolint:gosec // bounded by limit above
	return end, end <= limit
}

// decodeCompactAdaOnlyOutput handles the optimized Alonzo/Babbage form. It
// stores a packed payment credential, a packed 28-byte address payload plus
// network/type bits, and a compact coin instead of a full address.
func decodeCompactAdaOnlyOutput(raw []byte) (common.TransactionOutput, bool) {
	// tag + credential (tag/hash) + Addr28Extra (four words) + coin
	if len(raw) < 1+29+32+2 {
		return nil, false
	}
	cred := raw[1:30]
	if cred[0] > 1 || len(cred[1:]) != 28 {
		return nil, false
	}
	extra := raw[30:62]
	w0 := binary.LittleEndian.Uint64(extra[0:8])
	w1 := binary.LittleEndian.Uint64(extra[8:16])
	w2 := binary.LittleEndian.Uint64(extra[16:24])
	w3 := binary.LittleEndian.Uint64(extra[24:32])
	addressHash := make([]byte, 28)
	binary.BigEndian.PutUint64(addressHash[0:8], w0)
	binary.BigEndian.PutUint64(addressHash[8:16], w1)
	binary.BigEndian.PutUint64(addressHash[16:24], w2)
	binary.BigEndian.PutUint32(addressHash[24:28], uint32(w3>>32))
	addrType := uint8(1)
	if w3&1 != 0 { // payment credential is a key hash
		addrType = 0
	}
	if cred[0] == 1 { // MemPack staking credential tag: 1 is key hash
		// no type bit for a key staking credential
	} else { // script staking credential
		addrType += 2
	}
	address, err := common.NewAddressFromParts(
		addrType,
		uint8((w3>>1)&1),
		addressHash,
		cred[1:],
	)
	if err != nil {
		return nil, false
	}
	coin, coinEnd, ok := decodeCompactValueCoinWithEnd(raw[62:])
	if !ok || raw[62] != 0 {
		return nil, false
	}
	if raw[0] == 3 {
		// The datum hash is packed as four words, each read big-endian from
		// the hash and written little-endian.
		packed := raw[62+coinEnd:]
		var datumHash common.Blake2b256
		if len(packed) != len(datumHash) {
			return nil, false
		}
		for i := 0; i < len(datumHash); i += 8 {
			binary.BigEndian.PutUint64(
				datumHash[i:],
				binary.LittleEndian.Uint64(packed[i:]),
			)
		}
		return canonicalizeCompactOutput(&alonzo.AlonzoTransactionOutput{
			OutputAddress:   address,
			OutputAmount:    mary.MaryTransactionOutputValue{Amount: coin},
			OutputDatumHash: &datumHash,
		})
	}
	return canonicalizeCompactOutput(&shelley.ShelleyTransactionOutput{
		OutputAddress: address,
		OutputAmount:  coin,
	})
}

//nolint:gosec // bounds are checked before each compact-length conversion.
func decodeCompactValueCoinWithEnd(raw []byte) (uint64, int, bool) {
	if len(raw) < 2 || (raw[0] != 0 && raw[0] != 1) {
		return 0, 0, false
	}
	coin, consumed, ok := decodeMempackVarLen(raw[1:])
	if !ok {
		return 0, 0, false
	}
	if raw[0] == 0 {
		return coin, 1 + consumed, true
	}
	_, countBytes, ok := decodeMempackVarLen(raw[1+consumed:])
	if !ok {
		return 0, 0, false
	}
	length, lengthBytes, ok := decodeMempackVarLen(
		raw[1+consumed+countBytes:],
	)
	if !ok {
		return 0, 0, false
	}
	end, ok := compactSliceEnd(
		1+consumed+countBytes+lengthBytes,
		length,
		len(raw),
	)
	if !ok {
		return 0, 0, false
	}
	return coin, end, true
}

func decodeMempackVarLen(raw []byte) (uint64, int, bool) {
	var value uint64
	for i, b := range raw {
		if value > (math.MaxUint64 >> 7) {
			return 0, 0, false
		}
		value = value<<7 | uint64(b&0x7f)
		if b&0x80 == 0 {
			return value, i + 1, true
		}
		if i == 9 {
			return 0, 0, false
		}
	}
	return 0, 0, false
}

// parseCertState extracts voting, pool, and delegation state.
func parseCertState(state *ParsedInitialState, certStateRaw any) error {
	certState, ok := certStateRaw.([]any)
	if !ok || len(certState) < 3 {
		return nil // No cert state to parse
	}

	// voting_state = certState[0]
	if err := parseVotingState(state, certState[0]); err != nil {
		return fmt.Errorf("voting_state: %w", err)
	}

	// pool_state = certState[1]
	if err := parsePoolState(state, certState[1]); err != nil {
		return fmt.Errorf("pool_state: %w", err)
	}

	// delegation_state = certState[2]
	if err := parseDelegationState(state, certState[2]); err != nil {
		return fmt.Errorf("delegation_state: %w", err)
	}

	return nil
}

// parseVotingState extracts DReps and hot key authorizations.
//
//nolint:unparam // error return for consistency with other parse functions
func parseVotingState(state *ParsedInitialState, votingStateRaw any) error {
	votingState, ok := votingStateRaw.([]any)
	if !ok || len(votingState) < 2 {
		return nil
	}

	// DReps map at votingState[0]
	if drepsMap, ok := votingState[0].(map[any]any); ok {
		for k, v := range drepsMap {
			cred := extractCredentialHash(unwrapPointer(k))
			if cred != nil {
				state.DRepRegistrations = append(
					state.DRepRegistrations,
					cred.Credential,
				)
				credentialKey := mockledger.NewRewardAccountKey(*cred)
				state.DRepRegistrationsByCredential[credentialKey] = true
				if expiry, ok := extractDRepExpiry(v); ok {
					state.DRepExpiries[credentialKey] = expiry
				}
				if deposit, ok := extractDRepDeposit(v); ok {
					state.DRepDeposits[credentialKey] = deposit
				}
			}
		}
	}

	// Committee authorization state at votingState[1]. The sum is encoded as
	// [0, hotCredential] for an authorization and [1, anchor] for a
	// resignation.
	if hotKeyMap, ok := votingState[1].(map[any]any); ok {
		for k, v := range hotKeyMap {
			coldCredential := extractCredentialHash(unwrapPointer(k))
			if coldCredential == nil {
				continue
			}
			coldKey := mockledger.NewRewardAccountKey(*coldCredential)
			vArr, ok := v.([]any)
			if !ok || len(vArr) < 2 {
				continue
			}
			status, ok := unwrapPointer(vArr[0]).(uint64)
			if !ok {
				continue
			}
			switch status {
			case 0:
				hotKey := extractCredentialHash(unwrapPointer(vArr[1]))
				if hotKey != nil {
					state.HotKeyAuthorizationsByCredential[coldKey] = *hotKey
				}
			case 1:
				state.CommitteeResignations[coldKey] = true
			}
		}
		state.HotKeyAuthorizations = hotKeyAuthorizationsByHash(
			state.HotKeyAuthorizationsByCredential,
		)
	}

	return nil
}

// parsePoolState extracts pool registrations.
//
//nolint:unparam // error return for consistency with other parse functions
func parsePoolState(state *ParsedInitialState, poolStateRaw any) error {
	poolState, ok := poolStateRaw.([]any)
	if !ok || len(poolState) < 1 {
		return nil
	}

	// stakePoolParams at poolState[0], or the registered pool records at
	// poolState[1] when the VRF key index leads.
	pools, indexed := indexedPoolRecords(poolState)
	if !indexed {
		pools, _ = poolState[0].(map[any]any)
	}
	for k, v := range pools {
		poolId := extractBlake2b224(k)
		if poolId != nil {
			state.PoolRegistrations[*poolId] = true
			rewardAccount := extractPoolRewardAccount(v)
			if indexed {
				rewardAccount = extractPoolRecordAccount(v)
			}
			if rewardAccount != nil {
				state.PoolRewardAccounts[*poolId] = *rewardAccount
			}
		}
	}

	return nil
}

// indexedPoolRecords returns the pools of the node's PState,
// [vrfKeyHashes, stakePools, futureStakePoolParams, retiring]. The index maps
// a VRF key hash to its use count, which tells it from the pool map that
// leads the older [poolParams, futureParams, retiring, deposits] layout.
func indexedPoolRecords(poolState []any) (map[any]any, bool) {
	if len(poolState) != 4 {
		return nil, false
	}
	index, ok := poolState[0].(map[any]any)
	if !ok {
		return nil, false
	}
	for _, count := range index {
		if _, ok := unwrapPointer(count).(uint64); !ok {
			return nil, false
		}
	}
	pools, ok := poolState[1].(map[any]any)
	return pools, ok && len(pools) > 0
}

// extractPoolRecordAccount reads the account credential of a StakePoolState:
// [vrf, blsKey, pledge, cost, margin, account, ...]. Records written before
// the ledger added blsKey are one field shorter.
func extractPoolRecordAccount(raw any) *mockledger.RewardAccountKey {
	record, ok := unwrapPointer(raw).([]any)
	if !ok {
		return nil
	}
	index := 5
	if len(record) == 10 {
		index = 4
	}
	if len(record) <= index {
		return nil
	}
	return extractRewardAccountKey(record[index])
}

func extractDRepExpiry(raw any) (uint64, bool) {
	state, ok := unwrapPointer(raw).([]any)
	if !ok || len(state) == 0 {
		return 0, false
	}
	expiry, ok := unwrapPointer(state[0]).(uint64)
	return expiry, ok
}

// extractDRepDeposit reads the deposit a DRepState record carries. The
// ledger encodes DRepState as [expiry, anchor, deposit, delegs], so the
// deposit is the third element; older encodings without it report absence
// rather than zero.
func extractDRepDeposit(raw any) (uint64, bool) {
	state, ok := unwrapPointer(raw).([]any)
	if !ok || len(state) < 3 {
		return 0, false
	}
	deposit, ok := unwrapPointer(state[2]).(uint64)
	return deposit, ok
}

func extractPoolRewardAccount(raw any) *mockledger.RewardAccountKey {
	poolState, ok := unwrapPointer(raw).([]any)
	if !ok || len(poolState) <= 5 {
		return nil
	}
	return extractRewardAccountKey(poolState[5])
}

func extractRewardAccountKey(raw any) *mockledger.RewardAccountKey {
	if credential := extractCredentialHash(unwrapPointer(raw)); credential != nil {
		key := mockledger.NewRewardAccountKey(*credential)
		return &key
	}
	var addressBytes []byte
	switch value := unwrapPointer(raw).(type) {
	case []byte:
		addressBytes = value
	case cbor.ByteString:
		addressBytes = value.Bytes()
	}
	if len(addressBytes) == 0 {
		return nil
	}
	address, err := common.NewAddressFromBytes(addressBytes)
	if err != nil {
		return nil
	}
	credential, ok := address.StakeCredential()
	if !ok {
		return nil
	}
	key := mockledger.NewRewardAccountKey(credential)
	return &key
}

// parseDelegationState extracts stake registrations and reward balances.
//
//nolint:unparam // error return for consistency with other parse functions
func parseDelegationState(
	state *ParsedInitialState,
	delegationStateRaw any,
) error {
	delegationState, ok := delegationStateRaw.([]any)
	if !ok || len(delegationState) < 1 {
		return nil
	}

	// The vendored vectors wrap the unified credential map together with a
	// pointer map. Some synthetic fixtures provide the credential map directly.
	unifiedMapRaw := delegationState[0]
	if wrapper, ok := unifiedMapRaw.([]any); ok && len(wrapper) > 0 {
		unifiedMapRaw = wrapper[0]
	}

	if unifiedMap, ok := unifiedMapRaw.(map[any]any); ok {
		for k, v := range unifiedMap {
			cred := extractCredentialHash(unwrapPointer(k))
			if cred == nil {
				continue
			}
			balance, deposit, hasDeposit, registered := extractRewardAccountState(
				v,
			)
			if !registered {
				continue
			}
			state.StakeRegistrations[cred.Credential] = true
			accountKey := mockledger.NewRewardAccountKey(*cred)
			if state.StakeRegistrationsByCredential == nil {
				state.StakeRegistrationsByCredential = make(
					map[mockledger.RewardAccountKey]bool,
				)
			}
			state.StakeRegistrationsByCredential[accountKey] = true

			// Current AccountState values place stake-pool delegation third.
			if vArr, ok := v.([]any); ok && len(vArr) > 2 {
				if pool := extractBlake2b224(
					unwrapSingleton(unwrapPointer(vArr[2])),
				); pool != nil {
					state.PoolDelegationsByCredential[accountKey] = *pool
				}
			}

			// Current AccountState values place the DRep delegation fourth.
			// Retain the older third-position fallback for existing fixtures.
			if vArr, ok := v.([]any); ok {
				for _, idx := range []int{3, 2} {
					if len(vArr) <= idx {
						continue
					}
					if drep := extractDRepDelegation(unwrapPointer(vArr[idx])); drep != nil {
						if state.DRepDelegationsByCredential == nil {
							state.DRepDelegationsByCredential = make(
								map[mockledger.RewardAccountKey]common.Drep,
							)
						}
						state.DRepDelegationsByCredential[accountKey] = *drep
						if _, exists := state.DRepDelegations[cred.Credential]; !exists ||
							cred.CredType == common.CredentialTypeAddrKeyHash {
							state.DRepDelegations[cred.Credential] = *drep
						}
						break
					}
				}
			}

			state.RewardAccountBalances[accountKey] = balance
			if hasDeposit {
				state.StakeCredentialDeposits[accountKey] = deposit
			}
			// Keep the legacy hash-only view deterministic: prefer a key-hash
			// credential if both credential types carry the same hash.
			if _, exists := state.RewardAccounts[cred.Credential]; !exists ||
				cred.CredType == common.CredentialTypeAddrKeyHash {
				state.RewardAccounts[cred.Credential] = balance
			}
		}
	}

	return nil
}

func extractRewardAccountState(
	raw any,
) (balance, deposit uint64, hasDeposit, registered bool) {
	account, ok := raw.([]any)
	if !ok || len(account) == 0 {
		return 0, 0, false, false
	}

	switch balanceState := account[0].(type) {
	case uint64:
		if len(account) > 1 {
			deposit, hasDeposit = account[1].(uint64)
		}
		return balanceState, deposit, hasDeposit, true
	case []any:
		if len(balanceState) == 0 {
			return 0, 0, false, false
		}
		legacyAccount, ok := balanceState[0].([]any)
		if !ok || len(legacyAccount) == 0 {
			return 0, 0, false, false
		}
		balance, ok := legacyAccount[0].(uint64)
		if len(legacyAccount) > 1 {
			deposit, hasDeposit = legacyAccount[1].(uint64)
		}
		return balance, deposit, hasDeposit, ok
	case map[any]any:
		if len(balanceState) == 0 {
			return 0, 0, false, true
		}
		for _, reward := range balanceState {
			rewardPair, ok := reward.([]any)
			if !ok || len(rewardPair) < 2 {
				continue
			}
			balance, ok := rewardPair[1].(uint64)
			if ok {
				return balance, 0, false, true
			}
		}
		return 0, 0, false, true
	}

	return 0, 0, false, false
}

func extractDRepDelegation(raw any) *common.Drep {
	if credential := extractCredentialHash(raw); credential != nil {
		return &common.Drep{
			Type:       int(credential.CredType),
			Credential: append([]byte(nil), credential.Credential[:]...),
		}
	}
	items, ok := raw.([]any)
	if !ok {
		return nil
	}
	if len(items) != 1 {
		return nil
	}
	if wrapped, ok := items[0].([]any); ok {
		return extractDRepDelegation(wrapped)
	}
	drepType, ok := items[0].(uint64)
	if !ok || (drepType != common.DrepTypeAbstain &&
		drepType != common.DrepTypeNoConfidence) {
		return nil
	}
	return &common.Drep{Type: int(drepType)}
}

// parseUtxoState extracts UTxOs, governance state, and cost models.
func parseUtxoState(state *ParsedInitialState, utxoStateRaw any) error {
	utxoState, ok := utxoStateRaw.([]any)
	if !ok || len(utxoState) < 2 {
		return nil
	}

	// UTxOs at utxoState[0]
	if err := parseUtxos(state, utxoState[0]); err != nil {
		return fmt.Errorf("utxos: %w", err)
	}

	// Embedded pparams at utxoState[1] for cost models
	// Non-fatal: some vectors don't have cost models
	_ = parseCostModels(state, utxoState[1])

	// Gov state at utxoState[3] if present
	if len(utxoState) > 3 {
		if err := parseGovState(state, utxoState[3]); err != nil {
			return fmt.Errorf("gov_state: %w", err)
		}
	}

	return nil
}

// parseUtxos extracts UTxOs from various encoding formats.
//
//nolint:unparam // error return for consistency with other parse functions
func parseUtxos(state *ParsedInitialState, utxosRaw any) error {
	switch utxos := utxosRaw.(type) {
	case map[any]any:
		// Direct map encoding
		for k, v := range utxos {
			utxoId := extractUtxoId(k)
			if utxoId == "" {
				continue
			}
			parsedUtxo := extractParsedUtxo(utxoId, v)
			state.Utxos[utxoId] = parsedUtxo
		}
	case []any:
		// Array of [UtxoId, Output] pairs
		for _, pair := range utxos {
			if pairArr, ok := pair.([]any); ok && len(pairArr) >= 2 {
				utxoId := extractUtxoId(pairArr[0])
				if utxoId == "" {
					continue
				}
				parsedUtxo := extractParsedUtxo(utxoId, pairArr[1])
				state.Utxos[utxoId] = parsedUtxo
			}
		}
	}
	return nil
}

// extractUtxoId extracts a UtxoId string from various encodings.
func extractUtxoId(raw any) string {
	switch v := raw.(type) {
	case string:
		return v
	case []byte:
		// Could be raw CBOR or hex-encoded
		if len(v) == 34 {
			// [32-byte txHash, 2-byte index] packed
			return fmt.Sprintf("%x#%d", v[:32], binary.BigEndian.Uint16(v[32:]))
		}
		return hex.EncodeToString(v)
	case []any:
		// [txHash, index] array
		if len(v) >= 2 {
			var txHash string
			switch h := v[0].(type) {
			case []byte:
				txHash = hex.EncodeToString(h)
			case cbor.ByteString:
				txHash = hex.EncodeToString(h.Bytes())
			case string:
				txHash = h
			}
			var idx uint64
			switch i := v[1].(type) {
			case uint64:
				idx = i
			case int64:
				//nolint:gosec // idx from trusted CBOR data
				idx = uint64(i)
			}
			if txHash != "" {
				return fmt.Sprintf("%s#%d", txHash, idx)
			}
		}
	}
	return ""
}

// extractParsedUtxo extracts a ParsedUtxo from raw CBOR value.
func extractParsedUtxo(utxoId string, raw any) ParsedUtxo {
	utxo := ParsedUtxo{}

	// Parse utxoId to get txHash and index
	parts := strings.Split(utxoId, "#")
	if len(parts) == 2 {
		utxo.TxHash, _ = hex.DecodeString(parts[0])
		if idx, err := strconv.ParseUint(parts[1], 10, 32); err == nil {
			utxo.Index = uint32(idx) //nolint:gosec // checked by ParseUint
		}
	}

	// Try to decode as a BabbageTransactionOutput from raw CBOR
	// The raw value may be a cbor.Value that we need to re-encode first
	var outputCbor []byte
	switch v := raw.(type) {
	case cbor.RawMessage:
		outputCbor = v
	case cbor.Value:
		// Re-encode the Value to get raw CBOR for proper decoding
		var err error
		outputCbor, err = cbor.Encode(v.Value())
		if err != nil {
			return utxo
		}
	default:
		// Try to encode whatever we got
		var err error
		outputCbor, err = cbor.Encode(v)
		if err != nil {
			return utxo
		}
	}

	// Try to decode as BabbageTransactionOutput (supports both map and array formats)
	var babbageOutput babbage.BabbageTransactionOutput
	if _, err := cbor.Decode(outputCbor, &babbageOutput); err == nil {
		utxo.Output = babbageOutput
		return utxo
	}

	return utxo
}

// parseCostModels extracts cost models from embedded pparams.
//
//nolint:unparam // error return for consistency with other parse functions
func parseCostModels(state *ParsedInitialState, pparamsRaw any) error {
	// pparams is an array of 4 maps: [current, prev, future, proposed]
	pparamsArr, ok := pparamsRaw.([]any)
	if !ok || len(pparamsArr) < 1 {
		return nil
	}

	// Current pparams at index 0
	currentPParams, ok := pparamsArr[0].(map[any]any)
	if !ok {
		return nil
	}

	// Cost models are at key 15 (Conway) or similar
	costModelsKey := uint64(15)
	costModelsRaw, ok := currentPParams[costModelsKey]
	if !ok {
		return nil
	}

	costModelsMap, ok := costModelsRaw.(map[any]any)
	if !ok {
		return nil
	}

	for k, v := range costModelsMap {
		version, ok := k.(uint64)
		if !ok {
			continue
		}
		if arr, ok := v.([]any); ok {
			costs := make([]int64, len(arr))
			for i, c := range arr {
				switch cv := c.(type) {
				case uint64:
					//nolint:gosec // cost model values from trusted CBOR
					costs[i] = int64(cv)
				case int64:
					costs[i] = cv
				}
			}
			state.CostModels[uint(version)] = costs
		}
	}

	return nil
}

// parseGovState extracts governance state (proposals, committee, constitution).
func parseGovState(state *ParsedInitialState, govStateRaw any) error {
	govState, ok := govStateRaw.([]any)
	if !ok || len(govState) < 3 {
		return nil
	}

	// Parse proposals from govState[0]
	if err := parseProposals(state, govState[0]); err != nil {
		return fmt.Errorf("proposals: %w", err)
	}

	// Parse committee from govState[1]
	if err := parseCommittee(state, govState[1]); err != nil {
		return fmt.Errorf("committee: %w", err)
	}

	// Parse constitution from govState[2]
	if err := parseConstitution(state, govState[2]); err != nil {
		return fmt.Errorf("constitution: %w", err)
	}

	return nil
}

// parseProposals extracts governance proposals.
//
//nolint:unparam // error return for consistency with other parse functions
func parseProposals(state *ParsedInitialState, proposalsRaw any) error {
	// Proposals can be in different structures:
	// Option A: [[proposals_tree, root_params, root_hf, root_constitution], root_cc]
	// Option B: [proposals_tree, root_params, root_hf, root_cc, root_constitution]

	proposalsArr, ok := proposalsRaw.([]any)
	if !ok {
		return nil
	}

	// Current Conway encodes Proposals as [roots, omap]. The roots are a
	// four-element StrictMaybe relation in purpose order, and the OMap is a
	// flat sequence of complete GovActionState records.
	canonical := false
	if len(proposalsArr) == 2 {
		if records, ok := proposalsArr[1].([]any); ok {
			canonical = len(records) == 0
			for _, proposal := range records {
				record, ok := proposal.([]any)
				if !ok || len(record) < 7 {
					canonical = false
					break
				}
				canonical = true
			}
		}
	}
	if canonical {
		if roots, ok := proposalsArr[0].([]any); ok && len(roots) >= 4 {
			state.ProposalRoots.ProtocolParameters = extractWrappedEnactedRoot(
				roots[0],
			)
			state.ProposalRoots.HardFork = extractWrappedEnactedRoot(roots[1])
			state.ProposalRoots.ConstitutionalCommittee = extractWrappedEnactedRoot(
				roots[2],
			)
			state.ProposalRoots.Constitution = extractWrappedEnactedRoot(
				roots[3],
			)
		}
		if proposals, ok := proposalsArr[1].([]any); ok {
			for _, proposal := range proposals {
				if record, ok := proposal.([]any); ok && len(record) >= 7 {
					id := extractGovActionId(record[0])
					if id != "" {
						state.Proposals[id] = extractProposalInfo(record)
					}
				}
			}
		}
		return nil
	}

	var proposalsTree any
	var rootParams, rootHF, rootCC, rootConstitution any

	if len(proposalsArr) >= 2 {
		if inner, ok := proposalsArr[0].([]any); ok && len(inner) >= 4 {
			// Option A
			proposalsTree = inner[0]
			rootParams = inner[1]
			rootHF = inner[2]
			rootConstitution = inner[3]
			rootCC = proposalsArr[1]
		} else if len(proposalsArr) >= 5 {
			// Option B
			proposalsTree = proposalsArr[0]
			rootParams = proposalsArr[1]
			rootHF = proposalsArr[2]
			rootCC = proposalsArr[3]
			rootConstitution = proposalsArr[4]
		} else {
			proposalsTree = proposalsArr[0]
		}
	}

	// Extract proposal roots
	state.ProposalRoots.ProtocolParameters = extractEnactedRoot(rootParams)
	state.ProposalRoots.HardFork = extractEnactedRoot(rootHF)
	state.ProposalRoots.ConstitutionalCommittee = extractEnactedRoot(rootCC)
	state.ProposalRoots.Constitution = extractEnactedRoot(rootConstitution)

	// Parse proposals from tree
	if proposalsMap, ok := proposalsTree.(map[any]any); ok {
		for k, v := range proposalsMap {
			govActionId := extractGovActionId(k)
			if govActionId == "" {
				continue
			}
			info := extractProposalInfo(v)
			state.Proposals[govActionId] = info
		}
	}

	return nil
}

// extractWrappedEnactedRoot decodes a StrictMaybe GovActionId: [] means
// Nothing and [[txHash,index]] means Just.
func extractWrappedEnactedRoot(raw any) *string {
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return nil
	}
	if len(items) == 1 {
		return extractEnactedRoot(items[0])
	}
	return extractEnactedRoot(items)
}

// extractEnactedRoot extracts a GovActionId from a root structure.
func extractEnactedRoot(raw any) *string {
	if raw == nil {
		return nil
	}
	// Root can be [txHash, idx] or wrapped in additional structure
	if arr, ok := raw.([]any); ok && len(arr) >= 2 {
		govActionId := extractGovActionId(arr)
		if govActionId != "" {
			return &govActionId
		}
	}
	return nil
}

// extractGovActionId extracts a GovActionId string from [txHash, idx].
func extractGovActionId(raw any) string {
	switch v := raw.(type) {
	case []any:
		if len(v) >= 2 {
			var txHash string
			switch h := v[0].(type) {
			case []byte:
				txHash = hex.EncodeToString(h)
			case cbor.ByteString:
				txHash = hex.EncodeToString(h.Bytes())
			}
			var idx uint64
			switch i := v[1].(type) {
			case uint64:
				idx = i
			case int64:
				//nolint:gosec // idx from trusted CBOR data
				idx = uint64(i)
			}
			if txHash != "" {
				return fmt.Sprintf("%s#%d", txHash, idx)
			}
		}
	case string:
		return v
	}
	return ""
}

// extractProposalInfo extracts GovActionInfo from a proposal entry.
func extractProposalInfo(raw any) GovActionInfo {
	info := GovActionInfo{
		Votes:          make(map[string]uint8),
		RemovedMembers: make(map[mockledger.RewardAccountKey]bool),
		ProposedMembers: make(
			map[common.Blake2b224]uint64,
		),
		ProposedMembersByCredential: make(
			map[mockledger.RewardAccountKey]uint64,
		),
	}

	// Proposal structure: [id, cc_votes, drep_votes, pool_votes, procedure, proposed_in, expires_after]
	arr, ok := raw.([]any)
	if !ok || len(arr) < 7 {
		return info
	}

	// Extract votes from cc_votes (arr[1]), drep_votes (arr[2]), pool_votes (arr[3])
	extractVotes(info.Votes, arr[1], 0) // CC votes
	extractVotes(info.Votes, arr[2], 2) // DRep votes
	extractVotes(info.Votes, arr[3], 4) // Pool/SPO votes

	// procedure at arr[4]
	if procedure, ok := arr[4].([]any); ok {
		info.Deposit, info.ReturnAccount = extractProposalStake(procedure)
		info.ActionType,
			info.RemovedMembers,
			info.ProposedMembersByCredential = extractActionTypeAndMembers(procedure)
		info.ProposedMembers = committeeMembersByHash(
			info.ProposedMembersByCredential,
		)
		extractProposalPayload(&info, procedure)
	}

	// proposed_in at arr[5]
	if epoch, ok := arr[5].(uint64); ok {
		info.SubmittedEpoch = epoch
	}

	// expires_after at arr[6]
	if epoch, ok := arr[6].(uint64); ok {
		info.ExpiresAfter = epoch
	}

	return info
}

// extractProposalPayload preserves governance fields encoded inside the action
// payload rather than in the surrounding proposal record.
func extractProposalPayload(info *GovActionInfo, procedure []any) {
	if info == nil {
		return
	}
	var action []any
	for i := 2; i < len(procedure) && i <= 4; i++ {
		candidate, ok := procedure[i].([]any)
		if ok && len(candidate) > 0 {
			if _, ok := candidate[0].(uint64); ok {
				action = candidate
				break
			}
		}
	}
	if len(action) == 0 {
		return
	}
	if len(action) > 1 {
		if parent := extractGovActionId(action[1]); parent != "" {
			info.ParentActionId = &parent
		}
	}
	if len(action) < 3 {
		return
	}
	switch info.ActionType {
	case common.GovActionTypeNewConstitution:
		constitution, ok := action[2].([]any)
		if !ok || len(constitution) < 2 {
			return
		}
		if policyHash := rawBytes(constitution[1]); len(policyHash) > 0 {
			info.PolicyHash = policyHash
		}
	case common.GovActionTypeParameterChange:
		encoded, err := cbor.Encode(action[2])
		if err != nil {
			return
		}
		var update conway.ConwayProtocolParameterUpdate
		if _, err := cbor.Decode(encoded, &update); err == nil {
			info.ParameterUpdate = &update
		}
	case common.GovActionTypeUpdateCommittee:
		if len(action) > 4 {
			info.ProposedThreshold = decodeRat(action[4])
		}
	case common.GovActionTypeTreasuryWithdrawal:
		info.Withdrawals = decodeWithdrawals(action[1])
	case common.GovActionTypeHardForkInitiation,
		common.GovActionTypeNoConfidence,
		common.GovActionTypeInfo:
		// These action payloads do not expose additional fields that this
		// parser needs to preserve for final-state comparison.
	}
}

// decodeRat decodes a rational that was decoded generically from CBOR.
func decodeRat(raw any) *big.Rat {
	encoded, err := cbor.Encode(raw)
	if err != nil {
		return nil
	}
	var rat cbor.Rat
	if _, err := cbor.Decode(encoded, &rat); err != nil {
		return nil
	}
	return rat.Rat
}

// decodeWithdrawals decodes a treasury withdrawal map from reward-account
// bytes to lovelace, keyed by the credential that receives the funds.
func decodeWithdrawals(raw any) map[mockledger.RewardAccountKey]uint64 {
	encoded, err := cbor.Encode(raw)
	if err != nil {
		return nil
	}
	var withdrawals map[cbor.ByteString]uint64
	if _, err := cbor.Decode(encoded, &withdrawals); err != nil {
		return nil
	}
	result := make(map[mockledger.RewardAccountKey]uint64, len(withdrawals))
	for account, amount := range withdrawals {
		if key := extractRewardAccountKey(account); key != nil {
			// Distinct accounts can share a stake credential; a wrapped
			// sum would understate the withdrawal against the treasury.
			if amount > math.MaxUint64-result[*key] {
				return nil
			}
			result[*key] += amount
		}
	}
	return result
}

func rawBytes(raw any) []byte {
	switch value := raw.(type) {
	case []byte:
		return append([]byte(nil), value...)
	case cbor.ByteString:
		return append([]byte(nil), value.Bytes()...)
	default:
		return nil
	}
}

func extractProposalStake(
	procedure []any,
) (uint64, *mockledger.RewardAccountKey) {
	if len(procedure) < 2 {
		return 0, nil
	}
	deposit, ok := procedure[0].(uint64)
	if !ok {
		return 0, nil
	}
	return deposit, extractRewardAccountKey(procedure[1])
}

// extractVotes extracts votes from a vote map.
// voterTypeBase is the base voter type for this category:
//   - 0 for CC votes (0=hot key hash, 1=hot script hash)
//   - 2 for DRep votes (2=key hash, 3=script hash)
//   - 4 for SPO votes (4=pool key hash, no script variant)
//
// For CC and DRep, the credential type (0=key, 1=script) is added to the base.
// For SPO, the type is always 4 (pools use key hashes only).
func extractVotes(votes map[string]uint8, votesRaw any, voterTypeBase uint8) {
	votesMap, ok := votesRaw.(map[any]any)
	if !ok {
		return
	}

	for k, v := range votesMap {
		var credHash string
		var credType uint8 // 0=key hash, 1=script hash

		switch key := k.(type) {
		case []byte:
			// Raw bytes - assume key hash (type 0)
			credHash = hex.EncodeToString(key)
			credType = 0
		case cbor.ByteString:
			// Raw bytes - assume key hash (type 0)
			credHash = hex.EncodeToString(key.Bytes())
			credType = 0
		case stakeCredential:
			credHash = hex.EncodeToString(key.Hash[:])
			//nolint:gosec // CredType is 0 or 1
			credType = uint8(key.Type)
		case []any:
			// [type, hash] credential - extract actual credential type
			if cred := extractCredentialHash(key); cred != nil {
				credHash = hex.EncodeToString(cred.Credential.Bytes())
				//nolint:gosec // CredType is 0 or 1
				credType = uint8(cred.CredType)
			}
		}
		if credHash == "" {
			continue
		}

		// Vote value is typically just a uint (0=No, 1=Yes, 2=Abstain)
		var vote uint8
		var voteOk bool
		switch vv := v.(type) {
		case uint64:
			//nolint:gosec // vote values are 0-2
			vote = uint8(vv)
			voteOk = true
		case []any:
			// Could be wrapped in array
			if len(vv) > 0 {
				if voteVal, ok := vv[0].(uint64); ok {
					//nolint:gosec // vote values are 0-2
					vote = uint8(voteVal)
					voteOk = true
				}
			}
		}

		// Only record the vote if we successfully parsed it
		if !voteOk {
			continue
		}

		// Compute actual voter type:
		// - CC: base 0 + credType (0 or 1) = 0 or 1
		// - DRep: base 2 + credType (0 or 1) = 2 or 3
		// - SPO: base 4, credType ignored (always key hash)
		voterType := voterTypeBase
		if voterTypeBase < 4 {
			// CC and DRep support both key and script credentials
			voterType = voterTypeBase + credType
		}

		voterKey := fmt.Sprintf("%d:%s", voterType, credHash)
		votes[voterKey] = vote
	}
}

// extractActionTypeAndMembers extracts action type and proposed members from procedure.
func extractActionTypeAndMembers(
	procedure []any,
) (
	common.GovActionType,
	map[mockledger.RewardAccountKey]bool,
	map[mockledger.RewardAccountKey]uint64,
) {
	removed := make(map[mockledger.RewardAccountKey]bool)
	members := make(map[mockledger.RewardAccountKey]uint64)

	// Find action array in procedure (typically at indices 2-4)
	var actionArr []any
	for i := 2; i < len(procedure) && i <= 4; i++ {
		if arr, ok := procedure[i].([]any); ok && len(arr) >= 1 {
			if _, ok := arr[0].(uint64); ok {
				actionArr = arr
				break
			}
		}
	}

	if len(actionArr) < 1 {
		return 0, removed, members
	}

	actionType, _ := actionArr[0].(uint64)

	// For UpdateCommittee (type 4), extract removed credentials from the set
	// at actionArr[2] and proposed members from the map at actionArr[3].
	if actionType == 4 && len(actionArr) > 2 {
		var removedCredentials []any
		switch values := actionArr[2].(type) {
		case []any:
			removedCredentials = values
		case cbor.Set:
			removedCredentials = []any(values)
		}
		for _, value := range removedCredentials {
			cred := extractCredentialHash(unwrapPointer(value))
			if cred != nil {
				removed[mockledger.NewRewardAccountKey(*cred)] = true
			}
		}
	}
	if actionType == 4 && len(actionArr) > 3 {
		if membersMap, ok := actionArr[3].(map[any]any); ok {
			for k, v := range membersMap {
				cred := extractCredentialHash(unwrapPointer(k))
				if cred == nil {
					continue
				}
				if expiry, ok := v.(uint64); ok {
					members[mockledger.NewRewardAccountKey(*cred)] = expiry
				}
			}
		}
	}

	return common.GovActionType(actionType), removed, members
}

func committeeMembersByHash(
	members map[mockledger.RewardAccountKey]uint64,
) map[common.Blake2b224]uint64 {
	ret := make(map[common.Blake2b224]uint64, len(members))
	ambiguous := make(map[common.Blake2b224]bool)
	for credential, expiry := range members {
		hash := credential.Credential
		if ambiguous[hash] {
			continue
		}
		if _, exists := ret[hash]; exists {
			delete(ret, hash)
			ambiguous[hash] = true
			continue
		}
		ret[hash] = expiry
	}
	return ret
}

func hotKeyAuthorizationsByHash(
	authorizations map[mockledger.RewardAccountKey]common.Credential,
) map[common.Blake2b224]common.Blake2b224 {
	ret := make(map[common.Blake2b224]common.Blake2b224, len(authorizations))
	ambiguous := make(map[common.Blake2b224]bool)
	for credential, hotCredential := range authorizations {
		hash := credential.Credential
		if ambiguous[hash] {
			continue
		}
		if _, exists := ret[hash]; exists {
			delete(ret, hash)
			ambiguous[hash] = true
			continue
		}
		ret[hash] = hotCredential.Credential
	}
	return ret
}

// parseCommittee extracts committee members.
// NOTE: This function is kept for backwards compatibility but the actual committee parsing
// now happens in parseCommitteeFromRawCBOR which uses typed decoders to avoid circular pointer issues.
//
//nolint:unparam // error return for consistency with other parse functions
func parseCommittee(state *ParsedInitialState, committeeRaw any) error {
	// Committee parsing is now handled by parseCommitteeFromRawCBOR which uses
	// typed decoders from raw CBOR to avoid the circular pointer issue.
	// This function is kept for any cases where the raw CBOR parser fails.
	committeeArr, ok := committeeRaw.([]any)
	if !ok || len(committeeArr) < 1 {
		return nil
	}

	// Try to find the members map, handling different nesting levels
	var membersMap map[any]any

	// Check if committeeArr[0] is the members map directly
	if m, ok := committeeArr[0].(map[any]any); ok {
		membersMap = m
	} else if inner, ok := committeeArr[0].([]any); ok && len(inner) > 0 {
		// Nested array format: [[{members_map}, threshold]]
		if m, ok := inner[0].(map[any]any); ok {
			membersMap = m
		}
	}

	if membersMap == nil {
		return nil
	}

	for k, v := range membersMap {
		// Handle pointer wrapper that Go's cbor decoder uses for non-hashable keys
		key := unwrapPointer(k)

		cred := extractCredentialHash(key)
		if cred == nil {
			continue
		}

		var expiry uint64
		if exp, ok := v.(uint64); ok {
			expiry = exp
		}

		credentialKey := mockledger.NewRewardAccountKey(*cred)
		state.CommitteeMembersByCredential[credentialKey] = expiry
	}
	state.CommitteeMembers = committeeMembersByHash(
		state.CommitteeMembersByCredential,
	)

	return nil
}

// parseConstitution extracts constitution details.
//
//nolint:unparam // error return for consistency with other parse functions
func parseConstitution(state *ParsedInitialState, constitutionRaw any) error {
	// Constitution structure: [anchor, policy_hash] or [[url, hash], policy_hash]
	constitutionArr, ok := constitutionRaw.([]any)
	if !ok || len(constitutionArr) < 1 {
		return nil
	}

	state.Constitution = &ConstitutionInfo{}

	// Anchor at index 0
	if anchor, ok := constitutionArr[0].([]any); ok && len(anchor) >= 2 {
		if url, ok := anchor[0].(string); ok {
			state.Constitution.AnchorURL = url
		}
		switch h := anchor[1].(type) {
		case []byte:
			state.Constitution.AnchorHash = h
		case cbor.ByteString:
			state.Constitution.AnchorHash = h.Bytes()
		}
	}

	// Policy hash at index 1 (optional)
	if len(constitutionArr) > 1 {
		switch h := constitutionArr[1].(type) {
		case []byte:
			state.Constitution.PolicyHash = h
		case cbor.ByteString:
			state.Constitution.PolicyHash = h.Bytes()
		}
	}

	return nil
}

// extractPParamsHash searches ledger_state for protocol parameters hash.
func extractPParamsHash(ls []any) []byte {
	// Search through ledger state items for pparams hash
	// It's typically in gov_state[3] (the current pparams hash)
	for _, item := range ls {
		sub, ok := item.([]any)
		if !ok || len(sub) <= 3 {
			continue
		}

		// Check direct byte value at index 3
		switch v := sub[3].(type) {
		case []byte:
			if len(v) > 0 {
				return v
			}
		case cbor.ByteString:
			b := v.Bytes()
			if len(b) > 0 {
				return b
			}
		case []any:
			// Nested array: check sub[3][3]
			if len(v) > 3 {
				switch hashv := v[3].(type) {
				case []byte:
					if len(hashv) > 0 {
						return hashv
					}
				case cbor.ByteString:
					b := hashv.Bytes()
					if len(b) > 0 {
						return b
					}
				}
			}
		}
	}
	return nil
}

// extractPParamsHashFromRawCBOR extracts the protocol-parameter hash without
// decoding the complete ledger state into interface values.
func extractPParamsHashFromRawCBOR(ls []cbor.RawMessage) []byte {
	for _, itemRaw := range ls {
		var item []cbor.RawMessage
		if _, err := cbor.Decode(itemRaw, &item); err != nil || len(item) <= 3 {
			continue
		}

		var hash []byte
		if _, err := cbor.Decode(item[3], &hash); err == nil && len(hash) > 0 {
			return hash
		}

		var nested []cbor.RawMessage
		if _, err := cbor.Decode(item[3], &nested); err != nil ||
			len(nested) <= 3 {
			continue
		}
		if _, err := cbor.Decode(nested[3], &hash); err == nil &&
			len(hash) > 0 {
			return hash
		}
	}
	return nil
}

// unwrapPointer attempts to extract a usable value from CBOR's pointer wrappers.
// For non-hashable map keys, CBOR wraps the value in &keyValue (see cbor/value.go).
// We simply dereference the pointer to get the actual value.
func unwrapPointer(v any) any {
	// If it's a pointer to any, dereference once
	if ptr, ok := v.(*any); ok && ptr != nil {
		return *ptr
	}
	return v
}

func unwrapSingleton(v any) any {
	if items, ok := v.([]any); ok && len(items) == 1 {
		return items[0]
	}
	return v
}

// credentialTag returns the credential type for an integer tag of exactly 0
// (key hash) or 1 (script hash). Any other tag is not a credential.
func credentialTag(tag any) (uint, bool) {
	var n uint64
	switch t := tag.(type) {
	case uint64:
		n = t
	case int64:
		if t < 0 {
			return 0, false
		}
		n = uint64(t)
	default:
		return 0, false
	}
	if n > common.CredentialTypeScriptHash {
		return 0, false
	}
	return uint(n), true
}

// extractCredentialHash extracts a Credential from various encodings.
func extractCredentialHash(raw any) *common.Credential {
	switch v := raw.(type) {
	case []any:
		// [type, hash] format
		if len(v) >= 2 {
			cred := &common.Credential{}
			credType, ok := credentialTag(v[0])
			if !ok {
				return nil
			}
			cred.CredType = credType
			extracted := false
			switch h := v[1].(type) {
			case []byte:
				if len(h) == 28 {
					copy(cred.Credential[:], h)
					extracted = true
				} else if len(h) == 56 {
					// Handle hex-encoded bytes
					if decoded, err := hex.DecodeString(string(h)); err == nil && len(decoded) == 28 {
						copy(cred.Credential[:], decoded)
						extracted = true
					}
				}
			case cbor.ByteString:
				b := h.Bytes()
				if len(b) == 28 {
					copy(cred.Credential[:], b)
					extracted = true
				} else if len(b) == 56 {
					// Handle hex-encoded bytes
					if decoded, err := hex.DecodeString(string(b)); err == nil && len(decoded) == 28 {
						copy(cred.Credential[:], decoded)
						extracted = true
					}
				}
			case string:
				// Handle hex-encoded string
				if len(h) == 56 {
					if decoded, err := hex.DecodeString(h); err == nil && len(decoded) == 28 {
						copy(cred.Credential[:], decoded)
						extracted = true
					}
				}
			}
			// An all-zero hash is a valid credential, so extraction is tracked
			// rather than inferred from the value.
			if !extracted {
				return nil
			}
			return cred
		}
	case stakeCredential:
		cred := &common.Credential{}
		cred.CredType = uint(v.Type)
		cred.Credential = v.Hash
		return cred
	case string:
		// Handle hex-encoded credential hash (56 chars = 28 bytes)
		if len(v) == 56 {
			if decoded, err := hex.DecodeString(v); err == nil && len(decoded) == 28 {
				cred := &common.Credential{}
				copy(cred.Credential[:], decoded)
				return cred
			}
		}
	}
	return nil
}

// extractBlake2b224 extracts a Blake2b224 hash from various encodings.
func extractBlake2b224(raw any) *common.Blake2b224 {
	var hash common.Blake2b224
	switch v := raw.(type) {
	case []byte:
		if len(v) == 28 {
			copy(hash[:], v[:28])
			return &hash
		}
		// Handle hex-encoded bytes (56 chars = 28 bytes when decoded)
		if len(v) == 56 {
			if decoded, err := hex.DecodeString(string(v)); err == nil && len(decoded) == 28 {
				copy(hash[:], decoded)
				return &hash
			}
		}
	case cbor.ByteString:
		b := v.Bytes()
		if len(b) == 28 {
			copy(hash[:], b[:28])
			return &hash
		}
		// Handle hex-encoded bytes
		if len(b) == 56 {
			if decoded, err := hex.DecodeString(string(b)); err == nil && len(decoded) == 28 {
				copy(hash[:], decoded)
				return &hash
			}
		}
	case string:
		// Handle hex-encoded string
		if len(v) == 56 {
			if decoded, err := hex.DecodeString(v); err == nil && len(decoded) == 28 {
				copy(hash[:], decoded)
				return &hash
			}
		}
	}
	return nil
}
