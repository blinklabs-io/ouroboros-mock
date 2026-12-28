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
	"testing"

	"github.com/blinklabs-io/gouroboros/cbor"
	"github.com/blinklabs-io/gouroboros/ledger/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExtractCredentialHash(t *testing.T) {
	t.Parallel()

	hash := func(b byte) []byte { return bytes.Repeat([]byte{b}, 28) }
	for name, tc := range map[string]struct {
		raw  any
		want *common.Credential
	}{
		"all-zero key hash": {
			[]any{uint64(0), hash(0)},
			&common.Credential{CredType: common.CredentialTypeAddrKeyHash},
		},
		"all-zero script hash": {
			[]any{uint64(1), cbor.NewByteString(hash(0))},
			&common.Credential{CredType: common.CredentialTypeScriptHash},
		},
		"key hash": {
			[]any{uint64(0), hash(7)},
			&common.Credential{
				CredType:   common.CredentialTypeAddrKeyHash,
				Credential: common.Blake2b224(hash(7)),
			},
		},
		"short hash":             {[]any{uint64(0), hash(7)[:27]}, nil},
		"long hash":              {[]any{uint64(0), append(hash(7), 7)}, nil},
		"no hash":                {[]any{uint64(0), nil}, nil},
		"unknown type":           {[]any{uint64(2), hash(7)}, nil},
		"nil tag":                {[]any{nil, hash(0)}, nil},
		"nil tag with hash":      {[]any{nil, hash(7)}, nil},
		"negative tag":           {[]any{int64(-1), hash(0)}, nil},
		"negative tag with hash": {[]any{int64(-1), hash(7)}, nil},
		"string tag":             {[]any{"0", hash(0)}, nil},
		"bytes tag":              {[]any{[]byte{0}, hash(7)}, nil},
		"large signed tag":       {[]any{int64(2), hash(7)}, nil},
		"signed script tag": {
			[]any{int64(1), hash(7)},
			&common.Credential{
				CredType:   common.CredentialTypeScriptHash,
				Credential: common.Blake2b224(hash(7)),
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := extractCredentialHash(tc.raw)
			if tc.want == nil {
				assert.Nil(t, got)
				return
			}
			require.NotNil(t, got)
			assert.Equal(t, tc.want.CredType, got.CredType)
			assert.Equal(t, tc.want.Credential, got.Credential)
		})
	}
}
