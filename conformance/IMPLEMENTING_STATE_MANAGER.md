# StateManager Implementation Guide

This guide is for downstream projects — gouroboros, dingo, adder, or any third party — that want to run the conformance test harness against their own ledger or database implementation rather than the built-in `MockStateManager`.

---

## Architecture

```
conformance.Harness
    │
    │  StateManager interface (mutations)
    ▼
YourStateManager          ← you implement this
    │  GetStateProvider()
    ▼
YourBackend               ← wraps your real database / ledger
    │  implements ledger.StateProvider (read-only queries)
    ▼
your real DB / ledger code
```

The harness owns the test-execution loop: it parses vectors, drives events, and validates results. You supply the implementation underneath. The network protocol layer (handshake, chainsync, blockfetch) is not affected — only the persistence layer changes.

---

## Step 1 — Implement `ledger.StateProvider`

`ledger.StateProvider` ([ledger/backend.go](ledger/backend.go)) is the read-only surface the harness uses during transaction validation. It composes seven gouroboros interfaces:

```go
type StateProvider interface {
    lcommon.LedgerState   // NetworkId()
    lcommon.UtxoState     // UtxoById(), CostModels()
    lcommon.CertState     // StakeRegistration(), IsStakeCredentialRegistered(), IsRewardAccountRegistered()
    lcommon.SlotState     // SlotToTime(), TimeToSlot()
    lcommon.PoolState     // PoolCurrentState(), IsPoolRegistered(), IsVrfKeyInUse()
    lcommon.RewardState   // CalculateRewards(), GetAdaPots(), UpdateAdaPots(), GetRewardSnapshot(), RewardAccountBalance()
    lcommon.GovState      // CommitteeMember(), CommitteeMembers(), DRepRegistration(), DRepRegistrations(),
                          // Constitution(), TreasuryValue(), GovActionById(), GovActionExists()
}
```

Committee certificate validation also probes an optional authoritative
committee capability. Backends that model committee state must implement the
following methods, including when the modeled committee is empty:

```go
CommitteeStateAvailable() (bool, error)
CommitteeCredentialMember(common.Credential) (*common.CommitteeMember, error)
CommitteeHotCredentialMember(common.Credential) (*common.CommitteeMember, error)
```

The credential-aware methods must preserve key-versus-script credential types
and return only active, non-resigned members. A backend without this optional
capability fails closed for committee certificate validation; it must not
silently fall back to hash-only lookups.

Conway committee-update proposals are validated against the current epoch
through gouroboros' `common.EpochState`, which the POOL rules also read when it
is present. Return the epoch carried by the vector's state; transaction slots
are synthetic markers and do not define the vector's epoch timeline:

```go
EpochForSlot(slot uint64) (uint64, error)
```

A backend without it fails committee-update proposals with
`CommitteeExpiryEpochUnavailableError`.

Conway certificate deposits are checked against the deposit each stake
credential paid at registration, through gouroboros' optional
`common.StakeCredentialDepositState`:

```go
StakeCredentialDeposit(common.Credential) (*uint64, error)
```

Return the recorded deposit for a registered credential. A backend without it
fails a transaction with a certificate for a registered credential with
`CertificateDepositStateUnavailableError`, and a nil deposit for a
registered credential fails with `CertificateDepositStateInconsistentError`.

Add a compile-time check to catch missing methods early:

```go
var _ ledger.StateProvider = (*YourBackend)(nil)
```

Each method should read from your real database. Start with stub delegations to `MockStateManager` and replace them one at a time as your implementation matures (see [example_backend_test.go](example_backend_test.go) for the delegation pattern).

---

## Step 2 — Implement `conformance.StateManager`

`conformance.StateManager` ([state.go](state.go)) handles state mutations during test execution. Add the same compile-time check:

```go
var _ conformance.StateManager = (*YourStateManager)(nil)
```

### `LoadInitialState(state *ParsedInitialState, pp common.ProtocolParameters) error`

Called once per vector, before any events are processed. Your job is to hydrate your database from the parsed state so that subsequent reads through `GetStateProvider()` reflect that starting point.

`ParsedInitialState` fields:

| Field | Type | Description |
|-------|------|-------------|
| `CurrentEpoch` | `uint64` | Epoch number at vector start |
| `Utxos` | `map[string]ParsedUtxo` | UTxO set, keyed by `"txHash#index"` |
| `StakeRegistrationsByCredential` | `map[ledger.RewardAccountKey]bool` | Registrations keyed by credential type and hash |
| `StakeRegistrations` | `map[Blake2b224]bool` | Deprecated hash-only compatibility view |
| `RewardAccountBalances` | `map[ledger.RewardAccountKey]uint64` | Reward balances keyed by credential type and hash |
| `RewardAccounts` | `map[Blake2b224]uint64` | Deprecated hash-only compatibility view |
| `StakeCredentialDeposits` | `map[ledger.RewardAccountKey]uint64` | Original registration deposits; missing entries are unknown and must not be replaced with the current protocol-parameter deposit |
| `PoolRegistrations` | `map[Blake2b224]bool` | Registered pools |
| `CommitteeMembers` | `map[Blake2b224]uint64` | Cold key → expiry epoch |
| `HotKeyAuthorizations` | `map[Blake2b224]Blake2b224` | Cold key → hot key |
| `DRepRegistrations` | `[]Blake2b224` | Registered DRep credential hashes |
| `DRepDelegationsByCredential` | `map[ledger.RewardAccountKey]common.Drep` | Vote delegations keyed by full stake credential identity |
| `DRepDelegations` | `map[Blake2b224]common.Drep` | Deprecated hash-only compatibility view |
| `Proposals` | `map[string]GovActionInfo` | Active governance proposals |
| `ProposalRoots` | `ProposalRoots` | Last-enacted root for each action type |
| `Constitution` | `*ConstitutionInfo` | Current constitution (may be nil) |
| `PParamsHash` | `[]byte` | 32-byte hash of current protocol parameters |
| `CostModels` | `map[uint][]int64` | Plutus version → cost array |

Each `ParsedUtxo` carries the full `common.TransactionOutput` (decoded as `babbage.BabbageTransactionOutput`, which covers all fields through Conway).

The `pp` parameter is a deep copy of the protocol parameters loaded from `pparams-by-hash/` using `PParamsHash`. Store it; it may be updated later when `ParameterChange` proposals are enacted.

**Also initialize `GovernanceState` here.** The easiest way is to call `GovernanceState.LoadFromParsedState(state)` on a `NewGovernanceState()` instance — this populates all the committee, DRep, stake, pool, proposal, and root fields needed for harness pre-validation.

Implement `StateSnapshotProvider` when the manager supports final-state
comparison. Vectors with a `final_state` require `GetStateSnapshot` so the
harness can compare the complete observable state.

### `ApplyTransaction(tx common.Transaction, slot uint64) error`

Called after each event of type `Transaction` whose `success` field is `true`. Update your database with the transaction's effects:

1. **Remove consumed UTxOs**: iterate `tx.Consumed()` and delete each input.
2. **Add produced UTxOs**: iterate `tx.Produced()` and insert each output.
3. **Process certificates**: iterate `tx.Certificates()` and apply each:
   - `StakeRegistration` / `Registration` (types 0, 7): register the stake credential.
   - `StakeDeregistration` / `Deregistration` (types 1, 8): deregister the credential and remove its reward account.
   - `PoolRegistration` (type 3): register the pool; cancel any pending retirement.
   - `PoolRetirement` (type 4): schedule pool retirement at the stated epoch.
   - `AuthCommitteeHot` (type 14): record cold→hot key authorization.
   - `ResignCommitteeCold` (type 15): mark member as resigned, clear hot key.
   - `RegistrationDrep` (type 16): register the DRep credential.
   - `DeregistrationDrep` (type 17): deregister the DRep credential.
   - Types 9–13: combined stake/vote delegation — register and/or delegate as indicated.
4. **Record governance proposals**: iterate `tx.ProposalProcedures()` and store each with `ExpiresAfter = currentEpoch + govActionLifetime`.
5. **Record votes**: iterate `tx.VotingProcedures()` and update each proposal's vote map.
6. **Process withdrawals**: iterate `tx.Withdrawals()` and reduce each reward account balance by the withdrawn amount.

For **phase-2 invalid transactions** (`tx.IsValid() == false`): skip steps 1–6. Instead, consume only the collateral inputs (`tx.CollateralInputs()`) and add the collateral return output (`tx.CollateralReturnOutput()`) if present.

Also update your `GovernanceState` to match: register/deregister credentials, update pool retirements, add proposals and votes, apply withdrawals. The harness reads governance state directly from `GetGovernanceState()` for pre-validation.

### `ProcessEpochBoundary(newEpoch uint64) error`

Called for each `PassEpoch` event. Perform standard epoch-transition bookkeeping:

1. **Advance epoch**: update `GovernanceState.CurrentEpoch` to `newEpoch`.
2. **Enact previously ratified proposals**: for any proposal whose `RatifiedEpoch < newEpoch`, call your enactment logic and update proposal roots. Enactment happens one epoch *after* ratification.
3. **Ratify eligible proposals**: visit active proposals in priority order (NoConfidence, UpdateCommittee, NewConstitution, HardFork, ParameterChange, TreasuryWithdrawal). A proposal ratifies when, for purposes that have a root, its parent is that purpose's current root (which advances as earlier proposals ratify, so the parent need not yet be enacted), an UpdateCommittee action's new member terms end within `committeeMaxTermLength` epochs of `newEpoch`, the DRep and SPO stake-weighted thresholds and the per-member committee vote for its action type are met (the DRep threshold is zero during the bootstrap phase), a treasury withdrawal fits in the treasury, and no earlier NoConfidence, UpdateCommittee, NewConstitution or HardFork action ratified this epoch. Info actions never ratify. See `ratification.go` for the reference implementation and its documented edge cases. If ratified, set `RatifiedEpoch = newEpoch`.
4. **Expire old proposals**: remove proposals where `ExpiresAfter < newEpoch`, together with proposals chained off them. Return each removed proposal's deposit to its return account, or to the treasury when that account is not registered.
5. **Process pool retirements**: remove pools whose retirement epoch has arrived.

**Enactment effects by action type:**

| Action type | What to update |
|-------------|----------------|
| `ParameterChange` | Apply the parameter update to your stored protocol parameters. Call `GetProtocolParameters()` to get the current value; apply the update; store it. |
| `UpdateCommittee` | Merge proposed members into the committee; remove any removed members; set the committee threshold. |
| `NewConstitution` | Replace the constitution anchor and policy hash. |
| `NoConfidence` | Record in the `ConstitutionalCommittee` root, clear the committee and its threshold. |
| `HardForkInitiation` | Record in the `HardFork` root and set the protocol version. |
| `TreasuryWithdrawal` | Credit each registered recipient's reward account and debit the treasury; funds for unregistered recipients stay in the treasury. |
| `InfoAction` | Never ratified; removed at expiry with its deposit returned. |

After enacting a `ParameterChange`, refresh your in-memory protocol parameters so `GetProtocolParameters()` reflects the update. The harness calls `GetProtocolParameters()` after each epoch boundary.

### `GetStateProvider() StateProvider`

Return the `ledger.StateProvider` that the harness uses for read-only validation queries. This should reflect all state applied by prior `LoadInitialState`, `ApplyTransaction`, and `ProcessEpochBoundary` calls.

Return your real backend here. The harness passes it to `common.VerifyTransaction` and the governance pre-validation layer.

### `GetGovernanceState() *GovernanceState`

Return a pointer to your current `conformance.GovernanceState`. The harness uses this for governance pre-validation (certificate checks, proposal validation, voting procedure checks) before calling the core ledger verifier.

The simplest approach: maintain a `*GovernanceState` alongside your database and keep it in sync inside `ApplyTransaction` and `ProcessEpochBoundary`.

### Reward balances

Load reward balances from `ParsedInitialState.RewardAccountBalances` and update
them through transaction and epoch transitions. Expected final state is used
only for comparison after execution, never to seed or correct the backend.

The existing reward setter interfaces remain available to explicit callers,
but the harness does not call them. Credential-aware callers should use
`RewardAccountBalanceSetter`; the hash-only setter cannot represent a key
credential and a script credential sharing a hash.

### `GetProtocolParameters() common.ProtocolParameters`

Return the current protocol parameters. Initially these come from `LoadInitialState`. After a `ParameterChange` proposal is enacted in `ProcessEpochBoundary`, they should reflect the updated values.

Return the parameters by value (or a copy) — the caller may modify them.

### `Reset() error`

Clear all state so the next test vector starts from scratch. The harness calls this at the start of every vector (before `LoadInitialState`). Clear your database tables (or equivalent in-memory structures) and reinitialize `GovernanceState`.

---

## Step 3 — Wire into the harness

```go
func TestConformance(t *testing.T) {
    sm := newYourStateManager()

    h := conformance.NewHarness(sm, conformance.HarnessConfig{
        TestdataRoot: "path/to/conformance/testdata",
    })
    h.RunAllVectors(t)
}
```

`TestdataRoot` must point to the directory that contains `eras/conway/impl/dump/`. If you are running inside the `conformance` package itself, `"testdata"` is the correct value. External consumers should use an absolute path or embed the testdata.

---

## Incremental adoption

You do not have to implement everything at once. The delegation pattern from [example_backend_test.go](example_backend_test.go) lets you forward individual methods to `MockStateManager` while you build out your real implementation:

```go
type YourBackend struct {
    db    *yourdb.DB
    inner func() ledger.StateProvider // fallback to mock
}

func (b *YourBackend) UtxoById(id common.TransactionInput) (common.Utxo, error) {
    // Once your DB is ready, replace this with:
    // return b.db.GetUtxo(id)
    return b.inner().UtxoById(id)
}
```

Start with `ApplyTransaction` → UTxO changes → certificates → governance. Add `ProcessEpochBoundary` last once the epoch lifecycle is clear.

---

## Key behaviors to match

**Reward state isolation** — withdrawal validation reads balances derived from
initial state and applied events. Rollback resets to initial state and replays
retained events. Expected final-state balances must not influence execution.

**Phase-2 invalid transactions** — `ApplyTransaction` is called even when `tx.IsValid() == false`. Apply only collateral effects; do not apply outputs or certificates.

**Pool re-registration cancels retirement** — when a pool registers again (`PoolRegistration`), any scheduled retirement for that pool is cancelled.

**Enactment is E+1** — a proposal ratified in epoch N is enacted in epoch N+1. Do not enact proposals in the same epoch they are ratified.

**ParameterChange refreshes pparams** — the harness calls `GetProtocolParameters()` after each `ProcessEpochBoundary`. Ensure the returned value is updated after enactment.

**"No cost model" vectors** — the harness clears cost models from the protocol parameters before passing them to `LoadInitialState` for any vector whose title matches `nocostmodel` (case/separator-insensitive). Your implementation receives already-cleared parameters and does not need to detect these vectors itself.

**Protocol parameters are per-vector** — the harness provides a deep copy of pparams to `LoadInitialState`. Never share a pparams object between vectors; a `ParameterChange` enactment in one vector must not affect the next.

---

## See also

- [VECTOR_FORMAT.md](VECTOR_FORMAT.md) — CBOR layout of test vectors, event types, initial-state extraction paths, `pparams-by-hash/` lookup.
- [example_backend_test.go](example_backend_test.go) — compilable stub showing the full delegation pattern.
- [mock_state_manager.go](mock_state_manager.go) — reference implementation of every method above.
- [validation.go](validation.go) — pre-validation logic that runs against `GetGovernanceState()`.
- [state.go](state.go) — `StateManager` interface, `GovernanceState`, and `ParsedInitialState` types.
