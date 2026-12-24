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
	"math/big"
	"testing"

	"github.com/blinklabs-io/gouroboros/cbor"
	"github.com/blinklabs-io/gouroboros/ledger/conway"
	"github.com/stretchr/testify/require"
)

func TestApplyProtocolParameterUpdateConwayValidation(t *testing.T) {
	t.Parallel()

	t.Run("rejects an update outside the parameter domain", func(t *testing.T) {
		t.Parallel()
		pp := &conway.ConwayProtocolParameters{}
		err := ApplyProtocolParameterUpdate(pp, DecodedProtocolParameterUpdate{
			Era: "conway",
			value: &conway.ConwayProtocolParameterUpdate{
				A0: &cbor.Rat{Rat: big.NewRat(-1, 2)},
			},
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "a0")
	})

	t.Run("applies a valid update", func(t *testing.T) {
		t.Parallel()
		pp := &conway.ConwayProtocolParameters{}
		minFee := uint(155381)
		err := ApplyProtocolParameterUpdate(pp, DecodedProtocolParameterUpdate{
			Era: "conway",
			value: &conway.ConwayProtocolParameterUpdate{
				MinFeeA: &minFee,
			},
		})
		require.NoError(t, err)
		require.Equal(t, minFee, pp.MinFeeA)
	})
}
