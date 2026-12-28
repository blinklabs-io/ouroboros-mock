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

// Encode returns the NewEpochState CBOR.
func (s NewEpochState) Encode() ([]byte, error) {
	e := &encoder{}
	var protocolMajor uint
	if s.Governance.CurrentPParams != nil {
		protocolMajor = s.Governance.CurrentPParams.ProtocolVersion.Major
	}
	pools := s.CertState.Pools
	mark := e.snapShot(s.SnapShots.Mark, pools)
	setSnapShot := e.snapShot(s.SnapShots.Set, pools)
	goSnapShot := e.snapShot(s.SnapShots.Go, pools)

	govState := e.govState(s.Governance, e.drepStates(s.CertState), mark, s.CertState.Accounts)
	// Each position wraps its snapshot: mark with its epoch and Leios
	// committee size, set with an empty Leios committee.
	snapShots := record(
		record(mark.encoded, e.value(s.Epoch), e.value(0)),
		record(setSnapShot.encoded, list(nil)),
		record(goSnapShot.encoded),
		e.value(s.SnapShots.Fee),
	)

	utxoState := record(
		e.utxoMap(s.UTxOs),
		e.value(e.deposited(s)),
		e.value(s.Fees),
		govState,
		e.instantStake(s.UTxOs),
		e.value(s.Donation),
	)
	epochState := record(
		record(e.value(s.Treasury), e.value(s.Reserves)),
		record(e.certState(s.CertState, protocolMajor), utxoState),
		snapShots,
		e.nonMyopic(s.Likelihoods, s.RewardPot),
	)
	ret := record(
		e.value(s.Epoch),
		e.uintPoolMap(s.BlocksMadePrevious),
		e.uintPoolMap(s.BlocksMadeCurrent),
		epochState,
		// No reward update is in flight.
		maybe(nil),
		e.poolDistr(setSnapShot),
		// Conway has no stashed AVVM addresses.
		cborNull,
	)
	if e.err != nil {
		return nil, e.err
	}
	return ret, nil
}
