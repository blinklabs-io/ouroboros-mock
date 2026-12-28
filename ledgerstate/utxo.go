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
	"fmt"
	"slices"

	"github.com/blinklabs-io/gouroboros/cbor"
	"github.com/blinklabs-io/gouroboros/ledger/common"
)

// MemPack tags of the ledger's BabbageTxOut.
const (
	txOutCompact         = 0
	txOutCompactDH       = 1
	txOutAddrHash28      = 2
	txOutAddrHash28DH    = 3
	lastBaseAddressType  = 3
	baseAddressLength    = 57
	paymentScriptTypeBit = 1
	stakeScriptTypeBit   = 2
)

// appendVarLen writes a MemPack VarLen: big-endian 7-bit groups with the high
// bit set on all but the last.
func appendVarLen(dst []byte, v uint64) []byte {
	var groups []byte
	for first := true; first || v > 0; first = false {
		group := byte(v & 0x7f)
		if !first {
			group |= 0x80
		}
		groups = append(groups, group)
		v >>= 7
	}
	slices.Reverse(groups)
	return append(dst, groups...)
}

// appendPackedWords writes a hash the way the ledger packs it into Word64s:
// each word read big-endian and written in the little-endian host order.
func appendPackedWords(dst, hash []byte) []byte {
	for ; len(hash) >= 8; hash = hash[8:] {
		dst = binary.LittleEndian.AppendUint64(dst, binary.BigEndian.Uint64(hash))
	}
	return dst
}

// compactCoin writes an ada-only value: its tag, then the amount.
func compactCoin(dst []byte, amount uint64) []byte {
	return appendVarLen(append(dst, 0), amount)
}

// txOut returns the MemPack output in the representation the ledger picks:
// ada-only outputs at base addresses are stored as hashes.
func txOut(u UTxO) ([]byte, error) {
	addr, err := u.Address.Bytes()
	if err != nil {
		return nil, err
	}
	if len(addr) == 0 {
		return nil, errors.New("output address is empty")
	}
	addrType := addr[0] >> 4
	if addrType <= lastBaseAddressType {
		if len(addr) != baseAddressLength {
			return nil, fmt.Errorf("base address has %d bytes", len(addr))
		}
		payment, stake := addr[1:29], addr[29:]
		tag := byte(txOutAddrHash28)
		if u.DatumHash != nil {
			tag = txOutAddrHash28DH
		}
		// MemPack numbers ScriptHashObj 0 and KeyHashObj 1.
		stakeTag := byte(1)
		if addrType&stakeScriptTypeBit != 0 {
			stakeTag = 0
		}
		ret := append([]byte{tag, stakeTag}, stake...)
		ret = appendPackedWords(ret, payment[:24])
		extra := uint64(binary.BigEndian.Uint32(payment[24:]))<<32 |
			uint64(addr[0]&1)<<1
		if addrType&paymentScriptTypeBit == 0 {
			extra |= 1
		}
		ret = compactCoin(binary.LittleEndian.AppendUint64(ret, extra), u.Amount)
		if u.DatumHash != nil {
			ret = appendPackedWords(ret, u.DatumHash[:])
		}
		return ret, nil
	}
	tag := byte(txOutCompact)
	if u.DatumHash != nil {
		tag = txOutCompactDH
	}
	ret := appendVarLen([]byte{tag}, uint64(len(addr)))
	ret = compactCoin(append(ret, addr...), u.Amount)
	if u.DatumHash != nil {
		ret = append(ret, u.DatumHash[:]...)
	}
	return ret, nil
}

func compareTxIn(a, b UTxO) int {
	return cmp.Or(bytes.Compare(a.TxId[:], b.TxId[:]), cmp.Compare(a.Index, b.Index))
}

// utxoMap encodes the UTxO set as MemPack keys and values in byte strings.
func (e *encoder) utxoMap(utxos []UTxO) cbor.RawMessage {
	entries := make([]entry[UTxO], 0, len(utxos))
	for _, u := range utxos {
		out, err := txOut(u)
		if err != nil {
			e.fail(fmt.Errorf("utxo %x#%d: %w", u.TxId[:], u.Index, err))
		}
		entries = append(entries, entry[UTxO]{u, e.value(out)})
	}
	return ledgerMap(e, entries, compareTxIn, func(u UTxO) cbor.RawMessage {
		return e.value(binary.LittleEndian.AppendUint16(slices.Clone(u.TxId[:]), u.Index))
	})
}

// instantStake is the UTxO stake of each staking credential.
func (e *encoder) instantStake(utxos []UTxO) cbor.RawMessage {
	type stakeID struct {
		credType uint
		hash     common.Blake2b224
	}
	totals := map[stakeID]uint64{}
	for _, u := range utxos {
		addr, err := u.Address.Bytes()
		if err != nil {
			e.fail(err)
			continue
		}
		if len(addr) != baseAddressLength || addr[0]>>4 > lastBaseAddressType {
			continue
		}
		id := stakeID{common.CredentialTypeAddrKeyHash, common.NewBlake2b224(addr[29:])}
		if (addr[0]>>4)&stakeScriptTypeBit != 0 {
			id.credType = common.CredentialTypeScriptHash
		}
		totals[id] = e.sum(totals[id], u.Amount)
	}
	entries := make([]entry[common.Credential], 0, len(totals))
	for id, total := range totals {
		entries = append(entries, entry[common.Credential]{
			common.Credential{CredType: id.credType, Credential: id.hash},
			e.value(total),
		})
	}
	return e.credentialMap(entries)
}
