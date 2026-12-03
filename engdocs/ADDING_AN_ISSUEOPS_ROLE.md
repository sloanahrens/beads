# Adding an issueops role

The rule: **a new capability gets a new role interface and a new accessor.
Never append a method to an existing role.** That rule is why `storage.Storage`
once reached 139 methods and will not again. This page says what a new role
costs and which decisions recur. The model is `issueops.Counter`, the first role
added under the rule. Roles are cited by symbol, not by line: line citations
drift and a wrong one looks like a right one.

## Is it a role at all?

All three must be yes.

1. **Is it a different QUESTION?** A different shape of answer, not a different
   filter. `Counter` answers with a number, `Reader` with pages of issues; a
   count has no order, page or cursor, so folding it into `Reader` would give a
   request paging fields a count must ignore. A role may be born with several
   methods when they are two shapes of ONE question (`Count` and
   `CountByGroup`); the rule forbids appending later, not being born whole.
2. **Is it reached THROUGH a substrate?** A role is handed out by an accessor on
   a store or unit-of-work provider. Anything that CREATES a substrate (`bd
   init`'s filesystem and git provisioning) is constructor territory.
3. **Does a SIBLING already answer this, and do both survive?** Two roles can
   each be a different question and still be one capability split in two.
   `BatchCreator` and `BatchApplier` both write many beads in one transaction
   and both stay: they differ in what the caller may say (a homogeneous list vs
   a heterogeneous plan with intra-plan references and per-item guards), in the
   refusals a caller dispatches on (`item_*` members only make sense for a plan)
   and each has its own contract and front door. If a sibling would be left a
   shim over the new role (same refusals, same answer shape), the answer is one
   role.

A command may need TWO roles. The test is whether one caller can be entitled to
the read and not the write: `Bootstrapper` writes a workspace identity and
`InitVerifier` reads it, because bd reads an identity on paths where it must not
write one. A capability a caller must not have should not be reachable.

Ask each field's LIFETIME before folding it into a role. `bd init`'s prefix and
project id are written once and adopted; the fingerprints and recorded version
are refreshed on every init, so they stayed off the one-time write.

## The checklist

Steps 1 to 9 are the role; 10 and 11 make it the ONLY way in; 12 closes the
lint holes.

1. **The leaf contract**, `issueops/<role>.go`: request and result types and the
   interface, with the doc comment written as a SPECIFICATION (every promise a
   conformance case will cite). The package imports `internal/types`,
   `beadserrors` and stdlib only and exports no constructors. Templates:
   `readyclaimer.go`, `commenter.go`. A leaf in another namespace imports
   `beadserrors` and stdlib, and `internal/types` only if its plane holds
   issue-shaped things (`memoryops` does not).
2. **The shared request-to-filter builder**, for a filter-shaped request, beside
   its siblings in `internal/workapi` (`count.go`: `BuildCountFilter`,
   `ValidateCountGroup`). It is the single definition of what the command means
   and unit-testable with no database.
3. **The store-backed body**: `internal/workapi/store<role>/`, its own package
   (many `cmd/bd` files import workapi, so a constructor there is one line from
   a front door, and a front door that built the role directly would get one
   stripped of its decorators).
   - **When the body needs one TRANSACTION, step 3 moves down instead.** A body
     that must read twice from one snapshot (an existence probe plus the read it
     qualifies; a graph build plus hydration) cannot sit above
     `storage.DoltStorage`, which publishes methods, not transactions. The body
     is then a `…InTx` function in `internal/storage/issueops` (`cycle_report.go`
     `DetectCycleReportInTx`, `relations.go`, `edges.go`), and the store
     accessor is a few lines around its `withReadTx`/`withConn`. No constructor
     exists, so step 12 needs no entry.
   - Put what the answer MEANS in PURE functions (`CanonicalCyclePaths`,
     `BuildCycles`) so it is pinned in milliseconds without a database.
   - **Check that the unit of work can reach the body before promising it.**
     `MetadataCAS` and `TreeWalker` take a `DBTX`, exactly what `domain/db.Runner`
     publishes, so the unit-of-work leg reaches the same function. `BatchApplier`
     composes `ExecuteCreate`/`ExecuteUpdate`/`ExecuteClose`, which take a
     `*sql.Tx`, while a unit of work holds a `*sql.Conn` with a transaction
     open; so that role has TWO bodies and its contract says so at the top. The
     test is mechanical: does every function your body calls take an interface
     `Runner` satisfies?
   - Share everything you are not forced to duplicate, and describe honestly
     which half that is: `BatchApplier`'s two bodies share validation, the
     commit-message rule and the leaf end-gate walks, but collect edges and wrap
     refusals separately, so "the legs share their end gate" would overclaim.
4. **The unit-of-work body and its source interface**,
   `internal/storage/uow/<role>.go`: `type <Role>Source interface { <Role>()
   (publicops.<Role>, error) }`, implemented on `*doltSQLProvider`.
5. **The accessor on the interface**: one method and its doc on `storage.Storage`
   in `internal/storage/storage.go`, the file every role commit touches.
6. **The hook wrapper**, `internal/storage/hook_<role>.go`. A WRITE role wraps
   the inner surface and fires completion hooks (`hook_commenter.go`); a READ
   role recurses and returns the inner surface (`hook_issue_reader.go`,
   `hook_counter.go`). Either way the accessor must EXIST on the decorator,
   declared and never inherited; a reflection test enforces it. The split is
   about the HOOK VOCABULARY: `internal/hooks` publishes `on_create`,
   `on_update` and `on_close` only, so a write it cannot name recurses like a
   read (`hook_sweeper.go` is three lines: there is no `on_delete`). Say which
   it is and why in the file and in the wrapped/unwrapped table of
   `role_accessor_decorator_test.go`.
7. **The telemetry wrapper**, `internal/telemetry/<role>.go`. Reads are spanned
   too, so every method gets `storage.op` / `storage.done`.
8. **The store accessor**, `internal/storage/dolt/<role>.go`, delegating to
   step 3. A nil receiver returns `*storage.ErrUnsupported` naming the op.
9. **Every other implementer of `storage.Storage`.** The compiler finds them.
10. **The decorator enumerations.** Both `role_accessor_decorator_test.go` files
    (`internal/storage`, `internal/telemetry`) need the role declared on a fake
    store, its methods on a shared sentinel, and rows in the wrapped/unwrapped
    and error-propagation tables. There is NO name list to extend:
    `roleAccessorNames` is derived by reflection over `DoltStorage`, because the
    decorators embed it, so a new accessor is PROMOTED onto every one of them,
    everything still compiles, and a hand-kept list would never hear of it. A
    fake store (with its line in `newRoleAccessorStore`) and a sentinel still
    cost an edit. Add the layering pin: a write role expects the hook wrapper
    outermost, a read role the telemetry wrapper.
11. **The conformance contract and its wirings.**
    `backend/conformance/<role>_contract.go` holds the cases and the
    `<Role>Fixture`; the wirings are `internal/storage/{dolt,uow}/<role>_contract_test.go`,
    each a `roleFixtureKit` plus the accessor plus a prefix, with no adapter
    (the kit is frozen; a role slice does not edit it). Every case asserts what
    the leaf doc PROMISES. A backend that genuinely disagrees is parked at its
    WIRING with `skipKnownDivergence`, never by weakening the case.
    - Say how many independent bodies the legs are, at the top of the contract
      file. When the dolt accessor delegates to the step-3 body and the unit of
      work has its own, that is two readings; when all legs share one `…InTx`
      body, it is ONE reading plus an engine check. The run is still worth it
      (measured drift has lived in wrappers), but write cases for it: assert
      sentinels, not message text, and a typed error's fields.
    - A case that needs a state the role cannot produce gets a short closure on
      the fixture, built at each wiring over a seam the backend publishes
      (`CycleDetectorFixture.Exec`), documented as out-of-band.
    - Do not add role cases to the older `RunAll` suite: its `Factory` returns a
      bare `storage.DoltStorage`, which a unit-of-work provider never is, so a
      case there silently never runs on the backend most likely to diverge.
    - **Two gates fail the build if you skip this step, and take a reasoned
      waiver, not silence.** `TestEveryRoleMethodHasAContractCase`
      (`backend/conformance/role_coverage_gate_test.go`): every method of every
      facade interface must be called by a contract case; waive by adding
      `"<Role>.<Method>"` to `uncoveredRoleMethods` with a sentence of why. It
      fails on an entry naming no real method and on one since covered, so the
      change that writes the case deletes the waiver. And
      `unwiredContractEntrypoints` (`internal/storage/contract_leg_registry_test.go`):
      per leg, every exported conformance entrypoint must be wired; waive with
      `registerContractLegWaivers("<leg>", map[string]string{"<Entrypoint>": "why"})`
      from an `init()`. A second registration of one entrypoint is refused, and
      `adoptionCeiling` for a leg part-way through is asserted exactly: a
      ratchet, not a budget. Legs register from an `init()`, never by editing a
      literal, so a distribution can bring its own leg and waivers.
12. **The front door and the lint that keeps it there.** The CLI handler calls
    the role and nothing else: no filter, no config load, no hand-opened unit of
    work. Then close the holes in `.golangci.yml`: add the step-3 package to the
    `cmd-bd-role-constructors` depguard deny list, and if the command no longer
    names `types.IssueFilter`, REMOVE it from the forbidigo exception list (and
    decrement the count stated in the comment above it and in
    `issueops/reader.go`). Removing an entry there is how a role commit proves
    its front door reached the role. There is no HTTP front door in this tree
    (`internal/httpapi` was deleted in be-xu2.3), so there is no HTTP step.

Reach a role through its ACCESSOR, never its constructor: the accessor is where
each decorator adds its layer, so a caller that built the body directly gets it
unspanned and unhooked and the code looks ordinary. That is what the depguard
rule is for, and why the uow wirings assert through `provider.(<Role>Source)`.

**Every surface that EMBEDS the store or a use case** receives a new accessor
PROMOTED rather than declared, so the build stays green and the first symptom is
a nil dereference in somebody's stub. Grep for the embed, not the interface:
`storage.RoleFiresHooks` (a role whose hook decorator wraps needs a case),
`uow`'s notifying wrapper in both halves (the recording use case silently records
nothing for an inherited method; the notifying provider's missing accessor makes
a type assertion stop matching), and any `cmd/bd` stub store embedding
`storage.DoltStorage`. A READ role bites hardest: its decorator recurses, so the
call lands on the stub itself and a promoted accessor off a nil embed
dereferences nil. And `internal/storage/uow`'s own package run holds the parity
guards; a slice that runs only its contract has not run them.

## What it costs

`bd count` behind `Counter`, end to end: 6 new production files (leaf, builder,
store body, uow body, hook wrapper, telemetry wrapper) plus the store accessor;
3 edited (`storage.go`, `cmd/bd/count.go` and its sibling front door); about 4
new test files (contract plus wirings) and a builder unit test; 5 edited test
files (two decorator enumerations, the layering pin, the command's own, any
other implementer's stub); one `.golangci.yml` edit. Most of it is mechanical
once the leaf contract is written. The time goes into the leaf doc comment and
the conformance cases, because they decide what the role MEANS.

## Other namespaces

A capability that is not an issue plane gets its own leaf. `memoryops.Memories`
(the `kv.memory.*` plane behind `bd remember`, `recall`, `forget`, `memories`)
and `journalops.Journal` (the durable mutation journal's replay feed) are the two
so far; both leaves sit at the repository root (`memoryops/`, `journalops/`),
and `memoryops`' transaction body is in `internal/storage/memoryops`. Steps 1 to 11 transfer; these decisions did
not copy.

- **Alias sentinels DOWNWARD, to `beadserrors`, never sideways into `issueops`.**
  `memoryops/errors.go` declares `var ErrValidation = beadserrors.ErrValidation`;
  identity is the point, since every `errors.Is` site (error classification in
  `cmd/bd`, the contracts) matches one value. Aliasing `issueops` would put the
  issue package in a memory leaf's dependency graph. `beadserrors` holds the
  namespace-neutral vocabulary (`ErrValidation`, `ErrNotFound`,
  `ErrNotInitialized`, `ErrUnsupported`), and the `beadserrors-leaf` depguard rule
  keeps it to stdlib. Ask whether a leaf for a plane nobody has written would
  need the name; `ErrCloseBlocked` and `ErrDependencyCycle` name issue concepts
  and stay in `issueops`. A Go alias preserves identity in both directions, so a
  vocabulary can be moved later without touching its users; what grows is the
  number of leaves with the wrong dependency direction.
- **The lint entry follows step 3's address.** `memoryops` adds no deny entry
  because its step-3 body is a `*sql.Tx` function no front door holds. The test:
  does step 3 have an exported constructor returning the role interface, in a
  package `cmd/bd` can import? `store<role>` packages do; `…InTx` functions do
  not. A meaning package such as `internal/memoryapi` (key derivation, refusals,
  search filter) is deliberately importable: constructors are the boundary,
  meaning functions are not. Write an absent entry, or an absent CLI, down in the
  leaf doc as a decision.
- **A miss is a result field, not `ErrNotFound`, when the substrate cannot tell
  absent from empty.** The config table behind the memory plane cannot tell a
  missing row from one stored as the empty string, so `RecallResult.Found` is
  `Value != ""` and an empty row and no row are the same answer (`List` still
  enumerates the empty row because its key exists). Re-run the check for your
  seam: if a NOT NULL column or a distinct id makes the difference visible,
  `ErrNotFound` is honest and `Found` is a second spelling of it.
- **Declare an UNPINNABLE promise instead of faking a test.** "The probe and the
  act happen in one transaction" cannot be falsified single-threaded and a
  concurrent case is flaky. The contract header says so beside the vote count,
  names the structural mechanism that holds it (no two-call composition exists to
  regress into) and the probe that would upgrade it. A green case named for the
  promise is worse than none: a reviewer finds it and stops looking.
- **One method name, two signatures defeats a shared sentinel.**
  `Memories.List` and `Reader.List` cannot both be satisfied by one type, so each
  decorator test needs a second sentinel, and the telemetry table's rows need a
  per-row `inner` comparand naming the surface each must not equal. Otherwise a
  row compares a surface against a sentinel it can never equal and stays green
  against the regression it exists for. A shared fixture a new namespace cannot
  satisfy means the row you add may be unable to fail.
- **A role can have NO ACCESSOR** (`journalops.Journal` is reached by type
  assertion because a backend may not implement it). Then a reflection-only
  census cannot see it, so add it to `facadePackages` in
  `backend/conformance/role_coverage_scan_test.go`; the per-leg gate is
  entrypoint-scoped and needs nothing. Check which gate your role is invisible
  to. Absences (no decorator-table row, no `RoleFiresHooks` entry, no deny entry
  because the body is an `…InTx` function) should read as decisions.
- **A resolved boolean the caller supplies, never an inference,** when "off" and
  "empty" look identical: a disabled journal presents zero rows and a zero head,
  byte-identical to an enabled one nothing has written to.
- **Carving a role out of shipped code: alias FORWARD from the old home.** The
  moved names stayed as aliases (`type EventsJournalCursor = journalops.Journal`),
  so the tree compiled with no other non-test change and `errors.As` still
  matches one type. The leaf cannot name `internal/storage`, so canon goes down
  and the alias goes up. The promises must be reconstructed from working code:
  read the bodies at every boundary (a checkpoint at or above the head, a limit
  of 0, a head after a full prune) and state each in the leaf.
- **Keep the operator's half off the role, in writing.** The journal's prune and
  per-instance activation stay on `storage.EventsJournalAccessor` and
  `EventsJournalConfigurer`; a consumer entitled to read must not hold a delete.
  The conformance fixture borrows them as hooks (`JournalFixture.Prune`) and says
  so.

## When all legs share one body

`TreeWalker` and `MetadataCAS` have the stores wrap one `…InTx` function and the
unit of work reach it through the domain repository.

- **The domain seam pulls the meaning layer down past step 2's address.** The
  unit-of-work leg reaches the body through `internal/storage/domain`, so
  `domain` must name the request type, and `internal/workapi` already imports
  `domain`; the plan type and equality rule therefore live in `internal/storage`
  (`metadata_cas.go`, beside `ValidateMetadataKey`). Check the direction first;
  the compiler tells you late.
- **"Nothing to VERSION" is not "nothing was WRITTEN".** An ephemeral write
  changes no durable table (`ChangedTables.Add` drops the wisp tables), so the
  tx body returns an empty set for a swap that wrote a row. The store legs commit
  the SQL transaction either way and skip only the Dolt commit; the unit of work
  commits its SQL transaction through its commit message, so an empty message
  rolls the write back. Return the two facts separately
  (`issueops.MetadataCASWrite`) and keep a wisp case on every leg; it is the only
  case that tells them apart.
- **Measure what the substrate keeps before promising it.** The metadata column
  is a Dolt JSON column that decodes numbers through float64 (`9007199254740993`
  stores as `...992`, `1.0` as `1`), so canonicalizing the stored side is
  unfalsifiable, and `DiscardNoopIssueUpdates` already suppresses a no-op metadata
  write, so the body's own short-circuit is too. Each was mutated and watched
  stay green. Say in the contract which mechanism holds a promise, and name the
  substrate that would make it observable. One throwaway probe that seeds a row
  and reads the raw bytes settles it in a minute.
- **A result the caller feeds back must be READ, not echoed.** Answering with
  the request's bytes makes "what you get is what a later read sees" false and
  stops a retry loop converging on any value the store renormalizes. Re-read
  inside the deciding transaction and say so in the leaf.
- **Validation moves WITH the body when there is only one.** `ExecuteEdgeRead`
  leaves `ValidateEdgeReadRequest` to each accessor because that role has two
  bodies; `GraphCounter` has one, so validation runs inside `ExecuteEdgeCount`.
  Ask which shape you have before copying a sibling's accessor.
- **A role whose front doors land later still lands whole, and says so in the
  leaf** (`GraphCounter` shipped with no command). The sentence that makes an
  absence legible becomes a lie the day the door lands, so update the leaf then:
  a facade-only leaf carries a claim with an expiry date.
- **A JSON value in a wire type.** `encoding/json` sets a `*json.RawMessage` to
  nil on a present `null`, so a generated client cannot tell `{"current":null}`
  from an absent member. `x-go-type-skip-optional-pointer: true` (plus
  `nullable: true`) makes it a bare `json.RawMessage` without changing the wire;
  add a test that decodes a present null into the generated struct. There is no
  HTTP surface in this tree today, so this applies only if one returns.

## Retiring a test against a contract

Once a role has a contract, older ad-hoc tests look redundant. Some are, but a
pass of this kind found a dozen coverage losses and several tests that could not
fail, all green under build, vet, test and lint.

- **A mutation verdict is only true of the body you mutated.** A test is broken,
  the contract goes red on the same break, the verdict reads REDUNDANT, and the
  deleted test was watching a different body: `uow` runs its own bodies under
  `internal/storage/domain/`, and a store wrapper composes shared functions
  itself while the role path reaches them through `runIssueOperationTx` and never
  calls the wrapper. Name the body the deleted assertion observes and confirm the
  mutation was in it. Nothing automates this.
- **A wrapper is a composition the contract cannot see.** `DoltStore` exposes
  `UpdateIssueChecked`, `CloseIssueChecked` and `ClaimIssue` on
  `storage.DoltStorage` and assembles the shared bodies itself; disabling the
  wrapper's compare-and-set passed every contract case. With no other caller,
  keep a narrow routing residue
  (`internal/storage/dolt/checked_wrapper_smoke_test.go`).
- **Write the residue from the decision surface, not from the mutants you ran.**
  Enumerate each branch and option and ask whether anything would notice it going
  away. Half the missed cases were POSITIVE assertions: a wrapper that refuses
  correctly and never writes passed everything.
- **Ask what the fixture makes unobservable.** `is_blocked=1` seeded with no
  blocker edge short-circuits the guard; ready ids `1` and `10` have identical
  natural, lexical and query order and cannot see a dropped sort; a key removed
  by a later stage cannot witness the stages before it. Every case earns its
  place by going red against a mutation of its own subject.
- **Never let a role-answer assertion replace a raw-row one.** Reading a value
  back through the role passes on a corrupted table. `is_blocked` is derived and
  persisted, so the lifecycle and batch-closer contracts read the raw column
  (`lifecycle_close_reopen_contract.go` says so at the read).

`scripts/mutation-equivalence.sh` runs the red/red comparison in a disposable
worktree and refuses the four ways the measurement lies: a `-run` matching
nothing (`go test -run NoSuchTest` exits 0), a mutation changing no bytes, a
baseline that is not green, and a result grep that over-anchors leading
whitespace (`go test -v` indents subtests by four spaces, nested by eight).
