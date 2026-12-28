# ouroboros-mock
Go library and CLI framework for mocking Ouroboros connections

## Features

- Mock Ouroboros protocol conversations for testing
- Support for positive and negative test cases
- Easy-to-use conversation entry API

## Usage

### Basic Conversation

```go
mockConn := ouroboros_mock.NewConnection(
    ouroboros_mock.ProtocolRoleServer, // Mock acts as server
    []ouroboros_mock.ConversationEntry{
        ouroboros_mock.ConversationEntryHandshakeRequestGeneric,
        ouroboros_mock.ConversationEntryHandshakeNtCResponse,
    },
)
```
### Client Handshake Conversation

When mocking a client that initiates the handshake:

```go
mockConn := ouroboros_mock.NewConnection(
    ouroboros_mock.ProtocolRoleClient, // Mock acts as client
    []ouroboros_mock.ConversationEntry{
        ouroboros_mock.ConversationEntryHandshakeRequestOutput,    // Mock sends ProposeVersions
        ouroboros_mock.ConversationEntryHandshakeNtCResponseInput, // Mock expects AcceptVersion for NtC
    },
)
```

For NtN protocol:

```go
mockConn := ouroboros_mock.NewConnection(
    ouroboros_mock.ProtocolRoleClient, // Mock acts as client
    []ouroboros_mock.ConversationEntry{
        ouroboros_mock.ConversationEntryHandshakeRequestOutput,    // Mock sends ProposeVersions
        ouroboros_mock.ConversationEntryHandshakeNtNResponseInput, // Mock expects AcceptVersion for NtN
    },
)
```

### Protocol message and scenario builders

Message builders describe a server's expected client inputs and server outputs.
Pass `ProtocolRoleClient` to `NewConnection` when the attached gouroboros peer
is the client. Add the handshake entries before a protocol scenario.

```go
start := ouroboros_mock.NewPoint(startSlot, startHash)
end := ouroboros_mock.NewPoint(endSlot, endHash)
entries := []ouroboros_mock.ConversationEntry{
    ouroboros_mock.ConversationEntryHandshakeRequestGeneric,
    ouroboros_mock.ConversationEntryHandshakeNtNResponse,
}
scenario, err := ouroboros_mock.BlockFetchScenario(start, end, blockTypes, blocks)
if err != nil {
    panic(err)
}
entries = append(entries, scenario...)
mockConn := ouroboros_mock.NewConnection(ouroboros_mock.ProtocolRoleClient, entries)
```

`blocks` contains raw ledger block CBOR and `blockTypes` contains each block's
wire block type, as returned by the block's `Type()` method rather than its
ledger era ID. The builder encodes the wrapper required by BlockFetch. An
empty block slice produces `NoBlocks`; otherwise the scenario emits
`StartBatch`, each `Block`, and `BatchDone`. The client finishes with
`ClientDone`. `BlockFetchBlock` retains its existing complete single-block batch
behavior; `BlockFetchBlockResponse` wraps the supplied raw block and emits one response
within an open batch. The existing `BlockFetchBlock` takes an already encoded
block wrapper.

| Flow | Scenario builder |
| --- | --- |
| Forward headers in NtN | `ChainSyncForwardScenarioNtN` |
| Forward blocks in NtC | `ChainSyncForwardScenarioNtC` |
| Rollback in either mode | `ChainSyncRollbackScenario` |
| Intersection found or not found | `ChainSyncIntersectionScenario` |
| Block range or no blocks | `BlockFetchScenario` |
| Transaction IDs, bodies, and acknowledgement | `TxSubmissionScenario` |

These finite scenarios end with the client's protocol termination message and
do not close the connection. `ChainSyncScenario` retains its existing NtN
behavior with a final `RequestNext` awaiting another response. Intersection
success requires a point offered by the client. Transaction ID and body slices
must describe matching transactions in the same order and have equal lengths;
request counts cannot exceed the protocol's `uint16` limit. Both
transaction-ID requests block, because no IDs are outstanding when either is
sent; the final one permits the client to send `Done`.

Individual builders support ChainSync await/intersection responses, BlockFetch
batch boundaries, LocalTxMonitor acquisition and replies, LocalStateQuery
acquisition targets and results, PeerSharing, and parameterized KeepAlive
cookies. `LocalStateQueryResult` accepts a CBOR-encodable result value;
`LocalStateQueryQuery` preserves the typed query representation required by the
mock's input comparison. Peers and captured transactions retain their protocol
encoding, and callers supply valid ledger block and transaction content.

### Negative Test Cases

To test scenarios where errors are expected, set the `ExpectedError` field on conversation entries:

```go
mockConn := ouroboros_mock.NewConnection(
    ouroboros_mock.ProtocolRoleClient,
    []ouroboros_mock.ConversationEntry{
        ouroboros_mock.ConversationEntryInput{
            ProtocolId:    999, // Invalid protocol ID
            ExpectedError: "input message protocol ID did not match expected value: expected 999, got 0",
        },
    },
)
```

If the entry produces an error matching the `ExpectedError`, the conversation continues without failure. If the error does not match or no error occurs when expected, the mock will report an error.

### Reactive Peers

The `peer` package provides peers that answer a node over real Ouroboros
mini-protocols instead of a scripted conversation:

- `peer.Upstream` serves chain-sync and block-fetch from a fixture chain and
  collects transactions the node relays to it. `SwitchFork` moves it to a
  competing branch: clients are rolled back to the intersection and then sent
  the new branch.
- `peer.Follower` follows a node with chain-sync and block-fetch and records
  the headers, blocks and rollbacks it was served.
- `peer.TxPeer` offers fixture transactions through tx-submission and records
  what the node requests.

Each peer publishes events on a bounded, ordered channel. A full queue drops
new events without stalling protocols; `DroppedEvents()` reports the number
discarded. Tests that require every event must consume the channel as protocols
run and check that `DroppedEvents()` is zero.

### Ledger State Snapshots

The `ledgerstate` package encodes a Conway `NewEpochState`, the ledger state
cardano-node stores in a ledger snapshot, from typed accounts, pools, DReps,
UTxOs, pots, stake snapshots and governance state. The layout is that of
cardano-node 11.2.

```go
state := fixtures.ConwayLedgerState() // or a ledgerstate.NewEpochState literal
state.Treasury = 42
raw, err := state.Encode()
```

`fixtures.ConwayLedgerStateCBOR()` returns the committed encoding of
`fixtures.ConwayLedgerState()`; regenerate it with `go generate ./fixtures`.

The output is the `NewEpochState` alone, without the hard-fork combinator and
header state that wrap it in a snapshot file. UTxOs are written inline in the
MemPack form; a node using UTxO-HD keeps them in a separate tables file.
Multi-asset values, inline datums and reference scripts are not supported.

### Certificate Fixtures

The `certificates` package builds every certificate type through Conway.
`NewMoveInstantaneousRewards(source)` uses the Shelley wire pot IDs: 0 for
reserves and 1 for treasury. Select a signed credential reward map with
`WithRewards`, `WithRewardKey`, or `WithRewardScript`, or a coin transfer with
`WithOtherPot`. Reward maps and opposite-pot transfers are mutually exclusive;
empty maps and zero transfers remain distinct. The MIR builder copies its
inputs and returns independent certificate values.

`NewGenerator(seed)` draws certificate types and inputs deterministically
within a Go release, including both MIR targets. Pool reward accounts default
to testnet; `WithNetwork` selects their network ID. `StakeLifecycle`,
`PoolLifecycle`, and `DRepLifecycle` build related registration, delegation or
update, and retirement or deregistration sequences.

### Ledger State Fixtures

The `ledger` package's `NewLedgerStateBuilder` configures governance-purpose
roots with `WithGovPurposeRoots` (a lookup callback) or
`WithGovPurposeRootsValue` (a static value). A nonnil empty
`common.GovPurposeRoots` explicitly means no action of any purpose has been
enacted. An unconfigured builder or nil static value returns an error rather
than evidence of known empty governance state. A configured callback
takes precedence over the static value and preserves lookup errors.

## Command line listener

Run `ouroboros-mock demo.yaml` to listen for one connection and execute the
conversation. The process exits after the conversation finishes. Interrupting
the process cancels the listener and active conversation.
The first complete multiplexed message must arrive within the 10-second
node-to-node handshake proposal timeout.

```yaml
listener:
  network: tcp
  address: 127.0.0.1:3001
entries:
  - input:
      type: handshake.propose_versions
  - output:
      type: handshake.accept_version
      mode: node-to-node
      version: 13
      network-magic: 42
  - input:
      type: keepalive.request
      cookie: 123
  - output:
      type: keepalive.response
      cookie: 123
  - close: true
```

The listener accepts `tcp` and `unix` networks. A Unix listener requires an
unused socket path; existing files are preserved, and the socket created by
the listener is removed when it closes.

Each entry contains exactly one of `input`, `output`, `sleep` (a nonnegative Go
duration such as `100ms`), or `close: true`. Close must be the final entry.
Handshake proposals match the incoming message type. Handshake acceptance
requires `mode`, `version`, and `network-magic`; the supported demo versions
are node-to-node 13 and node-to-client 14. Keepalive requests match `cookie`
exactly and responses send the configured cookie. Unknown fields, unsupported
messages, multiple YAML documents, and ambiguous entries are rejected before
opening the listener. Numeric settings require unsigned YAML integers, string
settings require YAML strings, and close requires the literal boolean `true`.

## Benchmark experiments

The existing executable also runs [checksummed reactive peer experiments](benchmark/README.md),
with a reference-validated corpus, complete measurement contracts and explicit
observation finalization.
