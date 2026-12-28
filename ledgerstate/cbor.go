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
	"encoding/binary"
	"errors"
	"math"
	"slices"

	"github.com/blinklabs-io/gouroboros/cbor"
	"github.com/blinklabs-io/gouroboros/ledger/common"
)

const (
	majorArray = 0x80
	majorMap   = 0xa0
	// ledgerDefiniteMax is the largest collection cardano-ledger writes with
	// a definite length.
	ledgerDefiniteMax = 23
	setTag            = 258
)

var cborNull = cbor.RawMessage{0xf6}

// encoder keeps the first error so that layouts read as their field order.
type encoder struct{ err error }

func (e *encoder) fail(err error) {
	if e.err == nil {
		e.err = err
	}
}

func (e *encoder) value(v any) cbor.RawMessage {
	ret, err := cbor.Encode(v)
	if err != nil {
		e.fail(err)
	}
	return ret
}

// head is the header of a definite collection of at most ledgerDefiniteMax
// entries, which holds its length in the initial byte.
func head(major byte, n int) []byte {
	return []byte{major | byte(n)} // #nosec G115 -- n <= ledgerDefiniteMax
}

// record encodes a fixed-length ledger record.
func record(fields ...cbor.RawMessage) cbor.RawMessage {
	return slices.Concat(append([]cbor.RawMessage{head(majorArray, len(fields))}, fields...)...)
}

// collection writes a ledger list or map of n entries.
func collection(major byte, n int, entries []cbor.RawMessage) cbor.RawMessage {
	body := slices.Concat(entries...)
	if n <= ledgerDefiniteMax {
		return append(head(major, n), body...)
	}
	return append(append([]byte{major | 31}, body...), 0xff)
}

func list(items []cbor.RawMessage) cbor.RawMessage {
	return collection(majorArray, len(items), items)
}

func set(items []cbor.RawMessage) cbor.RawMessage {
	return append(binary.BigEndian.AppendUint16([]byte{0xd9}, setTag), list(items)...)
}

// maybe encodes a StrictMaybe: an empty or single-element list.
func maybe(value cbor.RawMessage) cbor.RawMessage {
	if value == nil {
		return record()
	}
	return record(value)
}

func orNull(value cbor.RawMessage) cbor.RawMessage {
	if value == nil {
		return cborNull
	}
	return value
}

type entry[K any] struct {
	key   K
	value cbor.RawMessage
}

// ledgerMap writes entries in the order of the ledger's Haskell key type and
// rejects duplicate keys.
func ledgerMap[K any](
	e *encoder,
	entries []entry[K],
	compare func(a, b K) int,
	key func(K) cbor.RawMessage,
) cbor.RawMessage {
	slices.SortFunc(entries, func(a, b entry[K]) int { return compare(a.key, b.key) })
	items := make([]cbor.RawMessage, 0, 2*len(entries))
	for i, item := range entries {
		if i > 0 && compare(entries[i-1].key, item.key) == 0 {
			e.fail(errors.New("duplicate map key"))
		}
		items = append(items, key(item.key), item.value)
	}
	return collection(majorMap, len(entries), items)
}

// compareCredentials orders script credentials before key credentials, as the
// ledger's Credential constructors do.
func compareCredentials(a, b common.Credential) int {
	return cmp.Or(
		cmp.Compare(b.CredType, a.CredType),
		bytes.Compare(a.Credential[:], b.Credential[:]),
	)
}

func (e *encoder) credential(c common.Credential) cbor.RawMessage {
	if c.CredType > common.CredentialTypeScriptHash {
		e.fail(errors.New("unknown credential type"))
	}
	return record(e.value(c.CredType), e.value(c.Credential.Bytes()))
}

func (e *encoder) credentialMap(entries []entry[common.Credential]) cbor.RawMessage {
	return ledgerMap(e, entries, compareCredentials, e.credential)
}

func (e *encoder) credentialSet(creds []common.Credential) cbor.RawMessage {
	slices.SortFunc(creds, compareCredentials)
	items := make([]cbor.RawMessage, len(creds))
	for i, c := range creds {
		items[i] = e.credential(c)
	}
	return set(items)
}

func comparePools(a, b common.PoolKeyHash) int {
	return bytes.Compare(a[:], b[:])
}

func poolMap[V any](
	e *encoder,
	values map[common.PoolKeyHash]V,
	value func(V) cbor.RawMessage,
) cbor.RawMessage {
	entries := make([]entry[common.PoolKeyHash], 0, len(values))
	for pool, v := range values {
		entries = append(entries, entry[common.PoolKeyHash]{pool, value(v)})
	}
	return ledgerMap(e, entries, comparePools, func(p common.PoolKeyHash) cbor.RawMessage {
		return e.value(p[:])
	})
}

func (e *encoder) uintPoolMap(values map[common.PoolKeyHash]uint64) cbor.RawMessage {
	return poolMap(e, values, func(v uint64) cbor.RawMessage { return e.value(v) })
}

// sum adds lovelace amounts, failing on overflow.
func (e *encoder) sum(a, b uint64) uint64 {
	if b > math.MaxUint64-a {
		e.fail(errors.New("lovelace total overflows uint64"))
	}
	return a + b
}
