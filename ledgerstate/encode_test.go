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

package ledgerstate_test

import (
	"encoding/binary"
	"encoding/hex"
	"math"
	"math/big"
	"os"
	"testing"

	"github.com/blinklabs-io/gouroboros/cbor"
	"github.com/blinklabs-io/gouroboros/ledger/common"
	"github.com/blinklabs-io/gouroboros/ledger/conway"
	"github.com/blinklabs-io/ouroboros-mock/ledgerstate"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// devnetNodeState is the ledger state a cardano-node 11.0.1 wrote on a devnet
// at epoch 4: [version, [telescope, headerState]].
const devnetNodeState = "testdata/devnet_node_11.0.1_epoch4.cbor"

// emptyList is SNothing, the BLS voting key that cardano-node 11.2 added to
// pool records and which the 11.0.1 capture therefore lacks.
var emptyList = cbor.RawMessage{0x80}

func items(t *testing.T, raw cbor.RawMessage) []cbor.RawMessage {
	t.Helper()
	var ret []cbor.RawMessage
	_, err := cbor.Decode(raw, &ret)
	require.NoError(t, err)
	require.NotNil(t, ret)
	return ret
}

func at(t *testing.T, raw cbor.RawMessage, path ...int) cbor.RawMessage {
	t.Helper()
	for _, idx := range path {
		list := items(t, raw)
		require.Greater(t, len(list), idx)
		raw = list[idx]
	}
	return raw
}

func byteMap(
	t *testing.T,
	raw cbor.RawMessage,
) map[cbor.ByteString]cbor.RawMessage {
	t.Helper()
	ret := map[cbor.ByteString]cbor.RawMessage{}
	_, err := cbor.Decode(raw, &ret)
	require.NoError(t, err)
	return ret
}

// requirePoolsWithBlsKey requires every pool record of got to be the node's
// record with an empty BLS key inserted at keyIdx.
func requirePoolsWithBlsKey(
	t *testing.T,
	node, got cbor.RawMessage,
	keyIdx int,
) {
	t.Helper()
	nodePools, gotPools := byteMap(t, node), byteMap(t, got)
	require.Len(t, gotPools, len(nodePools))
	for pool, nodeRecord := range nodePools {
		want := items(t, nodeRecord)
		want = append(want[:keyIdx:keyIdx],
			append([]cbor.RawMessage{emptyList}, want[keyIdx:]...)...)
		assert.Equal(t, want, items(t, gotPools[pool]), "pool %x", pool.Bytes())
	}
}

func hash28(t *testing.T, s string) common.Blake2b224 {
	t.Helper()
	b, err := hex.DecodeString(s)
	require.NoError(t, err)
	require.Len(t, b, 28)
	return common.Blake2b224(b)
}

func hash32(t *testing.T, s string) common.Blake2b256 {
	t.Helper()
	b, err := hex.DecodeString(s)
	require.NoError(t, err)
	require.Len(t, b, 32)
	return common.Blake2b256(b)
}

func keyCred(hash common.Blake2b224) common.Credential {
	return common.Credential{
		CredType:   common.CredentialTypeAddrKeyHash,
		Credential: hash,
	}
}

func scriptCred(hash common.Blake2b224) common.Credential {
	return common.Credential{
		CredType:   common.CredentialTypeScriptHash,
		Credential: hash,
	}
}

func baseAddress(
	t *testing.T,
	payment, stake common.Blake2b224,
) common.Address {
	t.Helper()
	addr, err := common.NewAddressFromParts(
		common.AddressTypeKeyKey,
		common.AddressNetworkTestnet,
		payment.Bytes(),
		stake.Bytes(),
	)
	require.NoError(t, err)
	return addr
}

// nodeLikelihoods reads the single-precision performance likelihoods.
func nodeLikelihoods(
	t *testing.T,
	raw cbor.RawMessage,
) map[common.PoolKeyHash][]float32 {
	t.Helper()
	ret := map[common.PoolKeyHash][]float32{}
	for pool, list := range byteMap(t, raw) {
		values := []float32{}
		for _, v := range items(t, list) {
			require.Len(t, v, 5)
			require.EqualValues(t, 0xfa, v[0])
			values = append(
				values,
				math.Float32frombits(binary.BigEndian.Uint32(v[1:])),
			)
		}
		ret[common.PoolKeyHash(pool.Bytes())] = values
	}
	return ret
}

// devnetInput is the typed form of the devnet capture.
func devnetInput(t *testing.T, node cbor.RawMessage) ledgerstate.NewEpochState {
	t.Helper()
	pool1 := hash28(t, "2b00dcd8850e3baa26295ce80c9a36898566e26665e14fe10950a6f7")
	pool2 := hash28(t, "b0f3f3effa2365ab4937cfd7dea054cb3fb7a5b1fb65bb99c436527c")
	cred1 := hash28(t, "9e7e6fd2fd18dd55a339f2d0c5266fbb3f400192d65c212b3539f553")
	cred2 := hash28(t, "b4988155d6cafe312d43949267afd902b2bad872256d183e86afce6d")
	port := uint32(3001)
	pool := func(
		operator common.Blake2b224,
		vrf, reward, host string,
	) ledgerstate.Pool {
		return ledgerstate.Pool{
			Operator:      common.PoolKeyHash(operator),
			VrfKeyHash:    hash32(t, vrf),
			Margin:        big.NewRat(0, 1),
			RewardAccount: keyCred(hash28(t, reward)),
			Relays: []common.PoolRelay{
				{Type: common.PoolRelayTypeSingleHostName, Port: &port, Hostname: &host},
				{Type: common.PoolRelayTypeMultiHostName, Hostname: &host},
			},
			Deposit: 500_000_000,
		}
	}
	pools := []ledgerstate.Pool{
		pool(
			pool1,
			"681a2a08519af348a49cdc8d2a077d5951fb601042d3b3f97819fce644570e6b",
			"7e79be4605be2c6ead7fbdc62acad996aa3eb1d3086ee937dc24689f",
			"p1.devnet",
		),
		pool(
			pool2,
			"3114a09f0cca1ea93e6478095273c2c974fbfe2c0dc4410d8c10e21aaf224f14",
			"8cd9e2a9f0cf28ce6b25cfb73777ad950319c07d0221103cb8280458",
			"p2.devnet",
		),
	}
	account := func(cred, delegate common.Blake2b224, rewards uint64) ledgerstate.Account {
		poolID := common.PoolKeyHash(delegate)
		return ledgerstate.Account{
			Credential: keyCred(cred),
			Rewards:    rewards,
			Deposit:    2_000_000,
			Pool:       &poolID,
		}
	}
	snapshot := func(amount1, amount2 uint64) ledgerstate.SnapShot {
		return ledgerstate.SnapShot{Stake: []ledgerstate.Stake{
			{Credential: keyCred(cred1), Amount: amount1, Pool: common.PoolKeyHash(pool1)},
			{Credential: keyCred(cred2), Amount: amount2, Pool: common.PoolKeyHash(pool2)},
		}}
	}

	committee := &ledgerstate.Committee{Threshold: big.NewRat(2, 3)}
	for _, h := range []string{
		"349e55f83e9af24813e6cb368df6a80d38951b2a334dfcdf26815558",
		"84aebcfd3e00d0f87af918fc4b5e00135f407e379893df7e7d392c6a",
		"b6012034ba0a7e4afbbf2c7a1432f8824aee5299a48e38e41a952686",
		"ce8b37a72b178a37bbd3236daa7b2c158c9d3604e7aa667e6c6004b7",
		"df0e83bde65416dade5b1f97e7f115cc1ff999550ad968850783fe50",
		"e8165b3328027ee0d74b1f07298cb092fd99aa7697a1436f5997f625",
		"f0dc2c00d92a45521267be2d5de1c485f6f9d14466d7e16062897cf7",
	} {
		committee.Members = append(committee.Members, ledgerstate.CommitteeMember{
			Cold:   scriptCred(hash28(t, h)),
			Expiry: 580,
		})
	}
	constitutionAnchor := common.GovAnchor{
		Url:      "ipfs://bafkreifnwj6zpu3ixa4siz2lndqybyc5wnnt3jkwyutci4e2tmbnj3xrdm",
		DataHash: hash32(t, "ca41a91f399259bcefe57f9858e91f6d00e1a38d6d9c63d4052914ea7bd70cb2"),
	}
	var pparams conway.ConwayProtocolParameters
	_, err := cbor.Decode(at(t, node, 3, 1, 1, 3, 3), &pparams)
	require.NoError(t, err)

	var utxos []ledgerstate.UTxO
	for i, cred := range []common.Blake2b224{cred1, cred2} {
		utxos = append(utxos, ledgerstate.UTxO{
			TxId:    common.Blake2b256{byte(i + 1)},
			Address: baseAddress(t, common.Blake2b224{0x01}, cred),
			Amount:  1_000_000_000_000,
		})
	}

	return ledgerstate.NewEpochState{
		Epoch: 4,
		BlocksMadePrevious: map[common.PoolKeyHash]uint64{
			common.PoolKeyHash(pool1): 63, common.PoolKeyHash(pool2): 104,
		},
		BlocksMadeCurrent: map[common.PoolKeyHash]uint64{
			common.PoolKeyHash(pool1): 63, common.PoolKeyHash(pool2): 81,
		},
		Treasury: 3_539_165_381,
		Reserves: 1_997_058_519_325,
		CertState: ledgerstate.CertState{
			Accounts: []ledgerstate.Account{
				account(cred1, pool1, 48_932_859),
				account(cred2, pool2, 45_782_435),
			},
			Pools:         pools,
			DormantEpochs: 4,
			GenesisDelegation: []ledgerstate.GenesisDelegation{{
				GenesisKeyHash:  hash28(t, "03285945d08cbdcd20c914da91924b4ff00ff5953a94335fbe09980f"),
				DelegateKeyHash: hash28(t, "5457b124a6897ce59bb8334b19dab8bcf83ef434daf2ad08ca49040b"),
				VrfKeyHash:      hash32(t, "2040857d5b4619536b6f99b5a72e3758479ec66d583a656fb31004006d919fd0"),
			}},
		},
		UTxOs: utxos,
		Governance: ledgerstate.Governance{
			Committee: committee,
			Constitution: ledgerstate.Constitution{
				Anchor:     constitutionAnchor,
				ScriptHash: hash28(t, "fa24fb305126805cf2164c161d852a0e7330cf988f1fe558cf7d4a64").Bytes(),
			},
			CurrentPParams: &pparams,
		},
		SnapShots: ledgerstate.SnapShots{
			Mark: snapshot(1_000_048_932_859, 1_000_045_782_435),
			Set:  snapshot(1_000_025_815_073, 1_000_023_402_450),
			Go:   snapshot(1_000_000_000_000, 1_000_000_000_000),
		},
		RewardPot:   4_436_032_916,
		Likelihoods: nodeLikelihoods(t, at(t, node, 3, 3, 0)),
	}
}

// TestEncodeMatchesNodeSnapshot requires the builder to reproduce a state
// cardano-node wrote. The inline UTxO map (a UTxO-HD node leaves it empty) is
// the only field not compared; the BLS key and snapshot wrappers that
// cardano-node 11.2 added are compared as additions to the capture.
func TestEncodeMatchesNodeSnapshot(t *testing.T) {
	t.Parallel()

	file, err := os.ReadFile(devnetNodeState)
	require.NoError(t, err)
	// [version, [ledgerState, headerState]], then the current era of the
	// telescope, [bound, [version, [tip, newEpochState, ...]]].
	node := at(t, file, 1, 0, 6, 1, 1, 1)
	got, err := devnetInput(t, node).Encode()
	require.NoError(t, err)
	require.Len(t, items(t, got), 7)

	same := func(name string, path ...int) {
		t.Helper()
		assert.Equal(
			t,
			hex.EncodeToString(at(t, node, path...)),
			hex.EncodeToString(at(t, got, path...)),
			name,
		)
	}
	same("epoch", 0)
	same("blocks made previous", 1)
	same("blocks made current", 2)
	same("account state", 3, 0)
	same("vstate", 3, 1, 0, 0)
	same("vrf key hashes", 3, 1, 0, 1, 0)
	same("future pool params", 3, 1, 0, 1, 2)
	same("retiring", 3, 1, 0, 1, 3)
	same("dstate", 3, 1, 0, 2)
	same("deposited", 3, 1, 1, 1)
	same("fees", 3, 1, 1, 2)
	same("proposals", 3, 1, 1, 3, 0)
	same("committee", 3, 1, 1, 3, 1)
	same("constitution", 3, 1, 1, 3, 2)
	same("current pparams", 3, 1, 1, 3, 3)
	same("previous pparams", 3, 1, 1, 3, 4)
	same("future pparams", 3, 1, 1, 3, 5)
	same("drep pulsing state", 3, 1, 1, 3, 6)
	same("instant stake", 3, 1, 1, 4)
	same("donation", 3, 1, 1, 5)
	same("fee snapshot", 3, 2, 3)
	same("non-myopic", 3, 3)
	same("reward update", 4)
	same("pool distribution", 5)
	same("stashed AVVM addresses", 6)
	requirePoolsWithBlsKey(t, at(t, node, 3, 1, 0, 1, 1), at(t, got, 3, 1, 0, 1, 1), 1)

	// mark, set and go: the node captured a bare [activeStake, pools].
	wrappers := [][]cbor.RawMessage{
		{{0x04}, {0x00}}, // epoch, committee size
		{emptyList},      // committee
		{},
	}
	for i, extra := range wrappers {
		wrapped := items(t, at(t, got, 3, 2, i))
		require.Len(t, wrapped, 1+len(extra), "snapshot %d", i)
		assert.Equal(t, extra, wrapped[1:], "snapshot %d", i)
		assert.Equal(
			t,
			at(t, node, 3, 2, i, 0),
			at(t, wrapped[0], 0),
			"snapshot %d active stake", i,
		)
		requirePoolsWithBlsKey(t, at(t, node, 3, 2, i, 1), at(t, wrapped[0], 1), 5)
	}
}
