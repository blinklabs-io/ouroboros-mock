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
	"reflect"
	"testing"

	"github.com/blinklabs-io/gouroboros/ledger/common"
	"github.com/blinklabs-io/gouroboros/ledger/conway"
	"github.com/blinklabs-io/ouroboros-mock/ledger"
	"github.com/stretchr/testify/require"
)

type committeeCapabilityProvider struct {
	available bool
	cold      *common.CommitteeMember
	hot       *common.CommitteeMember
}

func (p committeeCapabilityProvider) CommitteeStateAvailable() (bool, error) {
	return p.available, nil
}

func (p committeeCapabilityProvider) CommitteeCredentialMember(
	common.Credential,
) (*common.CommitteeMember, error) {
	return p.cold, nil
}

func (p committeeCapabilityProvider) CommitteeHotCredentialMember(
	common.Credential,
) (*common.CommitteeMember, error) {
	return p.hot, nil
}

func TestCommitteeCertificateLedgerStateDelegatesCapabilities(t *testing.T) {
	cold := &common.CommitteeMember{ColdKey: common.Blake2b224{0x31}}
	hot := &common.CommitteeMember{ColdKey: common.Blake2b224{0x32}}
	state := committeeCertificateLedgerState{
		LedgerState: ledger.NewLedgerStateBuilder().Build(),
		provider: committeeCapabilityProvider{
			available: true,
			cold:      cold,
			hot:       hot,
		},
	}

	available, err := state.CommitteeStateAvailable()
	require.NoError(t, err)
	require.True(t, available)

	gotCold, err := state.CommitteeCredentialMember(common.Credential{})
	require.NoError(t, err)
	require.Same(t, cold, gotCold)

	gotHot, err := state.CommitteeHotCredentialMember(common.Credential{})
	require.NoError(t, err)
	require.Same(t, hot, gotHot)
}

func TestConwayVectorRulesIncludeDepositRules(t *testing.T) {
	titles := []string{
		"Conway.Imp.ConwayImpSpec - Version 10.GOVCERT.fails for.invalid deposit provided with DRep registration cert",
		"Conway.Imp.ConwayImpSpec - Version 10.DELEG.Register stake credential.With incorrect deposit",
		"Conway.Imp.ConwayImpSpec - Version 10.GOV.Predicate failures.ProposalDepositIncorrect",
	}
	required := map[string]common.UtxoValidationRuleFunc{
		"UtxoValidateCertificateDeposits": conway.UtxoValidateCertificateDeposits,
		"UtxoValidateProposalDeposit":     conway.UtxoValidateProposalDeposit,
	}
	for _, title := range titles {
		present := make(map[uintptr]bool)
		for _, rule := range ValidationRulesForVector(title) {
			present[reflect.ValueOf(rule).Pointer()] = true
		}
		for name, rule := range required {
			if !present[reflect.ValueOf(rule).Pointer()] {
				t.Errorf("%s: rule set omits %s", title, name)
			}
		}
	}
}
