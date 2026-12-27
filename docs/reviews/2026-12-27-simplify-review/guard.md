# Area: guard (prefix GU)

Scope read in full: `gohome/internal/guard` (production and tests), `docker/denylist-test.sh` (read, not run). Base commit `be8bada8`. All trials were made in an exported copy (`<scratch>/guard`), nothing in the repo was changed.

## 1. Summary

- Production code is in good shape. Four small clean-ups save 40 lines (GU1 to GU4). Three others (GU5 to GU7) add 32 lines and make the code easier to follow or cheaper to run. With all of them the package goes from 2106 to 2098 lines.
- Tests: 4110 to 3292 lines (818 fewer, measured), with no denylist command, whitelist command or rule dropped. A few exact repeats of rules can also go (GT5).
- Decisions stay the same: old and new code were run side by side on 65,034 commands on three OS settings, and through 48,004 full `Guard.Check` calls in all modes. No difference. Details in "Evidence".
- C-G4 (guard mode as one value) is closed: ADR-034 says that the guard keeps two flags. Not proposed again.
- Nothing contradicts an ADR. GU3 and GU5 keep the names that ADR-036 uses.

### Evidence for "same decisions"

Old and new package were compiled into one test. Commands: every string literal of the package and its tests, each wrapper, interpreter, keyword and destructive word in 48 forms, and 60,000 random joins of those words with quotes, escapes, globs, operators and an invalid byte.

| Compared | Inputs | Differences |
|---|---|---|
| Word scan, bracket and glob position, `neverMatches`, `isSudoCommand`, `Suggest` (pattern and warning) | 65,034 commands on linux, windows and darwin settings | 0 |
| `ValidatePattern`: accepted or not, warning, exact error text | the first 5,000 commands and every sixth after that, as 6 rule forms each, per OS (about 78,400 accepted per OS, the rest refused) | 0 |
| `Guard.Check`: full `Decision`, full `ApprovalRequest`, and the second call after a saved rule | 12,001 commands in 4 modes (normal, yolo, auto safe, auto dangerous), with 9 frontend answers in turn (6 real, unknown, empty, error), and some inputs with bad JSON or the key `COMMAND` | 0 |
| Go fuzzing of the first two rows | 145,631 runs in one minute | 0 |

`hostGOOS` was switched for the OS rows; the run itself was on macOS only. The denylist regexes and `defaults.go` were not touched. `docker/denylist-test.sh` was not run; run it after merging (`docs/TODO` already lists it).

## 2. Findings

### GU1. One decoder for the shell command (open item D1 of the 12-12 review)
- Where: `denylist.go:69` (`Denies`), `compile.go:58` (`Allows`), `suggest.go:18` (`Suggest`).
- Needless: the same anonymous struct and `json.Unmarshal` three times.
- Change: `func shellCommand(input []byte) (command string, ok bool)` in `check.go`.
- Lines: about 8 fewer (measured with imports).
- Same behaviour: same struct decode. Do NOT use `tools.MainArg` here. It wants the exact key, while the struct also accepts `COMMAND`, so the denylist would see less. (The agent refuses such keys earlier, but the denylist should not depend on that.)
- Risk: low. Verify: guard tests. Tried.

### GU2. The four denials are built twice
- Where: `check.go:115` (`promptFrontend`), `check.go:176` (`askSudoPassword`), `check.go:202` (`refusedDecision`).
- Change: `deniedDecision(dec) Decision` for Deny, DenySteer, DenyContinue and Refuse. `promptFrontend` calls it for these four and keeps its own `unknown_outcome` default. `askSudoPassword` calls it for everything that is not an allow.
- Lines: about 8 fewer (measured).
- Same behaviour: an unknown outcome still gives `unknown_outcome` in the full prompt and `user_denied` in the password prompt. Both were in the comparison.
- Risk: low. Flowchart: node `g_refuse` is anchored to `guard.refusedDecision`. Change the anchor to `guard.deniedDecision` and regenerate `docs/design/flowchart.html`. All Reason literals stay, so the coverage test passes. Tried, the flowchart tests pass with the new anchor.

### GU3. A rule is compiled again right after it was checked
- Where: `interp.go:52` (`ValidatePattern`), `compile.go:22` (`Compile`), `suggest.go:10` (`Suggest`).
- Needless: `ValidatePattern` compiles the rule and throws the result away, and both callers compile it again. It also normalises the pattern a second time. One rule costs five regex compiles, and `Compile` has an error branch that cannot be reached.
- Change: `ValidatePattern(pat) (re *regexp.Regexp, warning string, err error)`. The callers use `re`. In the same edit, the two tool loops in `Compile` become one over `slices.Concat`.
- Lines: about 11 fewer (measured), with the early returns of `Suggest` that join up.
- Same behaviour: the same `compileShellPattern` result is returned instead of being rebuilt.
- Risk: low. It is used only inside the package; 21 lines in tests get one more `_`. Tried.

### GU4. Two scanners that look for a closing quote
- Where: `sudo.go:59` (`singleQuoteEnd`), `sudo.go:113` (`backtickEnd`).
- Needless: `backtickEnd` is `singleQuoteEnd` with escapes on and another end character.
- Change: `closingQuote(cmd string, start int, quote byte, escapes bool) int`.
- Lines: 13 fewer (measured).
- Risk: low. Verify: `TestIsSudoCommand`, `FuzzIsSudoCommand`. Tried.

### GU5. Split `literalWords.check` and `ValidatePattern` (open item C4 of the 12-12 review)
- Where: `interp.go:203` (84 lines, complexity 37), `interp.go:47` (62 lines, complexity 22).
- Needless: one function holds four separate checks, and the refusal text is built in three places (a closure in each function, and `hidesAssignment`).
- Change: `check` keeps only the choice (24 lines). `checkAssignments` (11), `checkInterpreter` (17), `checkWrapper` (21) and `programsStartingWith` (6) hold one check each. `refusal(pat, name) error` builds the text. In `ValidatePattern`, `runsCodeDirectly` and `checkBranch` are split off, which leaves 37 lines.
- Lines: about 8 more. The gain is reading, not size.
- Same behaviour: the error text was compared byte for byte.
- Risk: medium (safety code, own commit). Verify: guard tests. Tried.

### GU6. Build the probe commands once (optional)
- Where: `interp.go:52` (`ValidatePattern`), `variants`, `codeFlags`.
- `ValidatePattern` tries each rule on about 3,800 made-up commands (7 spellings of each program, with 11 flags) and builds these strings again for every rule. A `sync.OnceValue` list builds them once.

  | Benchmark (Apple M4) | Before | After |
  |---|---|---|
  | One rule checked | 148 us, 4,030 allocs | 76 us, 134 allocs |
  | Whitelist of 20 rules at startup | 2.8 ms | 1.4 ms |
  | A `Check` that ends in a prompt | 160 us | 81 us |

  About 11 lines more. Risk low, same order, so the same program is named in the error. Tried.

### GU7. One quote state machine (optional)
- `scanWords` (`interp.go:163`) and `unquotedAny` (`interp.go:535`) hold the same quote and escape rules twice. If one is changed alone, the glob check and the word check disagree. A small `quoteScanner` with `next(r) charRole` serves both. About 12 lines more. Medium risk, no speed gain. Tried. `maskQuotes` stays apart: it reads nested `$(...)` and always as a POSIX shell (ADR-036).

### How often one command is parsed in one check
A shell call that ends in a prompt decodes the JSON four times, runs `scanWords` five times for the command, `unquotedAny` twice, and the sudo check twice (`Check` and `Suggest`). Outside the rule check this is small: 2.3 us for the denylist, 2.3 us for the whitelist, 1.2 us for sudo. An allowed call takes about 7 us in total. Passing a parsed command through all functions would save microseconds and couple the checks, so it is not proposed.

## 3. Tests

Measured with all of GT1 to GT4: 4110 to 3292 lines. Coverage of the package goes from 96.1% to 96.8% of statements (trial code and trial tests). Run time is the same (about 1.3 s).

Checked with mutations: 174 small changes to the code (`check.go`, `auto.go`, and a random 90 from the other files) were run against the old and the new tests. The old tests catch 170, the new ones the same 170 and one more. For `denylist.go` and `sudo.go`, all 37 such changes were run with the final tests (GT4 included): both sets catch the same 29. The 174 were run before GT4 was added.

### GT1. Table for guard decisions (`guard_test.go`)
- 25 tests with the same set-up become the 19 rows of `TestCheck_Decisions`, plus one `TestCheck_AllowAlways`. They are: `Yolo_NoFrontendCall`, `AllowOnce`, `Deny`, `DenySteer`, `DenyContinue`, `Refuse`, the denylist tests except `NonShellTool`, the `WhitelistedSudo`, `YoloSudo` and `SudoPasswordOnly` tests for each answer, `ChainedSudo`, `NonSudoCommand`, and the two `AllowAlways` tests.
- Each row compares the whole `Decision` and the whole `ApprovalRequest`, so it covers every assertion of the removed tests, and more. New: the `unknown_outcome` decision. No test noticed when that decision was changed to allow the call.
- `fakefrontend_allowAlways` goes; `fakeFrontend` does the same.
- `TestCheck_SavedRuleHasNoSaveError` (`persist_test.go:93`) goes: `TestCheck_AllowAlways` now also asserts that `SaveError` is nil, with the same kind of rule and file.
- Kept: frontend error, parked, Windows, non-shell tool, refused rule, "adds nothing" (checks the file). Risk: low. Tried.

### GT2. Table for auto mode (`auto_test.go`), 208 lines fewer
- 13 tests become 15 rows with tool, input, verdict, what happens during the classifier call, number of classifier calls, request and decision. One `during func()` field replaces `offClassifier`, `yoloClassifier` and `cancel`.
- Kept as own tests: no classifier, cancelled context, the switch between yolo and auto, auto off. Risk: low. Tried.

### GT3. Shared helpers
- Lines: GT1 and GT3 together 539 fewer (measured, helpers included).
- `check(t, g, tool, input) Decision` (stops on an error), `shellRules(rules...)`, `wantAllows`, `wantDenied`, `wantSuggested`, `wantNoSuggestion` and `wantRules(t, refused|warned|plain, patterns...)`.
- They replace about 30 copies of the same loop. Every command and rule stays in its test. This also removes the `dupl` hit at `interp_test.go:228` and `:357`. Risk: low. Tried.

### GT4. Table for `CompileDenylist` (`denylist_test.go`), 71 lines fewer
- 8 tests become 13 rows against one denylist that holds a bad regex, a substring, a regex and an entry with two spaces, plus the empty list. Each row also checks which entry matched. Risk: low. Tried.

### GT5. Exact repeats in the rule lists (not removed in the trial)
- `TestValidatePatternPartialWordRules` (`interp_test.go:158`) repeats 3 warned and 6 plain rules of `TestValidatePatternWarns` and `TestValidatePatternPlain`: same string, same function, same expected result, no OS switch. `^python3?` is twice in `TestValidatePatternRefused`. Joining the first test into the other two saves about 8 lines. Read only.
- No denylist or whitelist command was found that is safe to drop. Commands that look alike in `defaults_test`, `wrappers_test` and `review_test` take different regex branches (wrapper with a value flag, redirect, `eval` with quotes), so all stay.

## 4. Bugs or behaviour changes found

- No bug found.
- Test gap: no test covers an unknown approval outcome. GT1 closes it. No frontend sends one today.

## 5. Checked and left alone

- **Yolo and auto as two flags (C-G4):** ADR-034 keeps them.
- **`CompileDenylist`:** 5 lines, reachable only from tests, but `agent/run_test.go:468` uses it from another package, so it cannot move to a test file. `LoadDenylist` cannot use it, because it adds entries in steps.
- **`persist.go`, the three-way branch in `save` and `persistToFile`:** a shared helper saves about 3 lines and hides that shell rules are compared after normalising. The `gocritic` hint (switch instead of if-else) is style only.
- **`containsPattern`:** the test calls it "legacy", but it also serves rules written by hand without `^`, which are allowed.
- **`rulePrefix` on each call:** only for commands that start with `NAME=`, about 2 us.
- **`resolvePath`, `canonicalPrefix`, `within`, `sameAsDir`:** they overlap, but each covers a case (missing folder, Windows names, letter case, other spellings). A change needs a test on Windows.
- **The regex builders in `wrappers.go` and `defaults.go`, and the git tables:** already built from shared lists. No repeat worth a change.
- **`load_*.go`, `flock_*.go`, `webhost.go`:** nothing to gain.
- **`FuzzSuggest_AllowsItsOwnCommand` and `TestSuggest_AlwaysAllowsItsOwnCommand`:** same property, but the test also covers Windows and spacing in normal runs.

## Suggested order

GU1 to GU4 in one commit, tests GT1 to GT5 in a second, GU5 in its own commit, GU6 and GU7 only if wanted. To see each step against the old tests, do the code first and the test clean-up after it.
