# Area: tui-dialogs

Scope: approval, question, panel, choice rows, select list, model selector, setup wizard, settings editor, session browser, help and background menu in `gohome/internal/tui`, with their tests, at `be8bada8`. Paths below are relative to `gohome/internal/tui`.

## 1. Summary

- Four production findings, all tried together in a scratch copy: **-246 production lines** (measured).
- Test merges and removals, also tried: **-675 test lines** (measured). Package coverage goes from 96.5% to 96.6%.
- `TestArgsInALowWindow` goes from about 6.9 s to 0.9 s with the same checks. The package tests use about 10.6 s of user CPU instead of 17.1 s.
- **One crash found (TD-B1):** in `/config`, Ctrl+E and "y" can panic after an unsaved rename, or after adding two models. Reproduced in the original code. A fix was tried.
- The panel, question, approval, viewer and background menu already share one renderer, scroll state, option rows and key line. Little is left to merge there.
- Golden files are byte-identical, `docs/design` regenerates with no diff (done in the copy only), `golangci-lint` reports 0 issues, `go vet` passes for darwin, linux and windows, and all packages pass. No flowchart anchor names a function that is renamed or removed.

How "same behaviour" was checked: one test ran the same random scenarios in the original and in the trial copy and wrote every frame, answer, notice and saved file to a log of about 820,000 lines. Both logs were byte-identical. It covers 9,000 approval models (12,479 answers), 1,500 questions, 4,000 lists, 1,500 text overlays, 2,500 editor runs, 2,500 wizard runs and 60,000 wrapped preview rows. Colours are included. It ran on the production changes before the test merges; no production code changed after it.

Scratch files, all under `<scratch>`: trial copy `tui-dialogs`, full diff `tui-dialogs-zz/tui-dialogs-trial.diff`, comparison tests `tui-dialogs-zz/zz_*.txt`, crash fix `tui-dialogs-fix`.

## 2. Findings

### TD1. The wizard describes the keys it owns four times

- **Where:** `config_wizard_save.go` `entryOwned` :11, `entryValues` :20, `buildObject` :54, `ownedPath` :112, with `editObject` :144 and `setOrDelete` :162. Also `config_wizard.go` `selectStep` :163, `presetItems` :227, `buildStep` (denylist steps) :410, `rebuildConfirmStep` :471, `scaffoldDenylist` :567, `newWizardSelectList` :695.
- **Repeated:**
  - The same key names are in a list of owned keys, a map of values, the code that writes them, and a switch that recognises them. A new wizard step must change all four.
  - `editObject` and `setOrDelete` do what `config.SetValue` and `config.DeleteValue` already do for the settings editor.
  - Four places build a list and then set `onCancel` by hand. The denylist step has its own lookup map, and the colour list sorts its names by hand.
- **Change:** one `keys()` returns path and value; nil means "remove".

```go
entry("maxTokens", w.maxTokens, w.maxTokens > 0)
add(w.appendText != "", w.appendText, "systemPrompt", "append")
```

  `buildObject` loops over it with `SetValue` or `DeleteValue`. `ownedPath` asks if a path is in it. `showList(items, onCancel, onSelect)` builds the lists.
- **Lines:** -84 (measured: -61 and -23).
- **Behaviour:** `buildObject` gave the same bytes for 100,000 random wizard states and files, also for files with null or wrong types. `buildObject` keeps a small step for that: an empty or wrong `systemPrompt` or `theme` is removed first. `ownedPath` differs only for `webSearch.backend` and `.baseURL` while web search is off. There the parent `webSearch` is owned and is skipped first, so the result of a repair is the same.
- **Risk:** low to medium (writes the settings file). **ADR-020:** same rules. **Verify:** `TestWizardSaveMerges` (TD-T3), `TestRepair*`, `TestSaveRefusesUnloadableFile`. **Tried.**

### TD2. The select list caches, special-cases and nests more than it needs

- **Where:** `selectlist.go` `initSelectItems` :38, `Render` :60, `HandleInput` :158, `applyFilter` :221; `model_selector.go` (whole file); `help_overlay.go` `Render` :27; caller `model_slash.go:213`; `session_browser.go:70`.
- **Needless:**
  - Every item stores lower-case copies of its texts. The filter can lower them when a key is typed.
  - `confirmDelete` holds an index, but it is always the selected row. A bool is enough, and three range checks go.
  - `Render` cuts texts that already fit, checks for a description twice, and builds wrapped lines in a second list. The part for one row becomes `row(i, width)`.
  - `applyFilter` has its own case for an empty filter, which the loop handles.
  - `ModelSelectorComponent` wraps the list only to unwrap the item in `SetOnSelect`. `NewModelSelector` can take the callback and return the list. Sorting becomes one loop.
  - `HelpOverlay.Render` joins its lines into one string inside a slice. All callers join lines anyway.
- **Lines:** -98 (measured).
- **Risk:** low. The anchor `NewModelSelector` stays. **Verify:** `selectlist_test`, `TestListsAndTokensFitALowWindow`, `TestWizardStepsFitTheWindow`, golden files. **Tried.**

### TD3. The settings editor asks y/n in two ways, and parses the same objects by hand

- **Where:** `settings_editor.go` `HandleInput` :158, `modelNamesIn` :318, `view` and `merged` :333-351, `dirty` :359, `jsonEqual` :365; `settings_editor_edit.go` `pending` :47; `settings_editor_model.go` `handleModel` :76, `handleConfirm` :101, `promptLines` :213; `settings_editor_render.go` `applies` :227, `modelCells` :245, `footerPairs` :275; `settings_editor_save.go` `save` :66, `handleAskDiscard` :156, `changedModels` :214.
- **Repeated:**
  - "Delete this model?", "Discard and open the editor?" and "Discard and run the wizard?" use a bool, a string, two key handlers, three prompt cases and three footer cases.
  - The main screen and the model screen each handle the arrow and page keys.
  - `pending(tab)` only returns `objs[tab]`. `dirty(global) || dirty(project)` is written four times. `view` and `merged` repeat the decode with its fallback.
  - `changedModels` repeats `modelNamesIn`.
- **Change:** one `ask{question, yes, do}` with one handler; `moveKey`, `anyDirty` and `decodeOrDefault`; no `pending` and no `applies`. `dirty` compares key by key and skips the parsing when the bytes are equal.
- **Lines:** -50 (measured).
- **Speed:** a frame with 10 models takes 0.34 ms instead of 0.39 ms, and 1,762 instead of 2,709 allocations. Not visible to the user.
- **Risk:** low to medium. **ADR-028:** no contradiction. The anchors `NewSettingsEditor` and `checkDisk` stay. **Verify:** `settings_editor_*_test`, `config_editor_*` golden files. **Tried.**
- Apply after or together with TD-B1: both touch `discard` and its callers.

### TD4. Approval: small repeats

- **Where and change:**
  - `newField(prompt, placeholder)` for the text field setup in `newApprovalPrompt` (`approval.go:132-147`, three times) and `newQuestionPrompt` (`question.go:49`).
  - `scrollApprovalPage` joins `scrollApprovalSummary` (`model_approval.go:136-148`); both callers always call the two together. The anchored name stays.
  - The reasons why Allow always is refused move from three separate checks in `allowApproval` (:150) into `alwaysError()`, next to `alwaysOff()`.
  - `CachedSudoPassword()` replaces two copies of "caching is on and a password is stored" (:172, :264).
  - `wrapRow` (`approval_preview.go:147`) uses `takeWidth` in place of its own character loop.
- **Lines:** -14 (measured). The gain is mostly clarity.
- **Behaviour:** what is shown and which key does what is unchanged (9,000 random approval models, 60,000 wrapped rows).
- **Risk:** low, but this is safety code. **Verify:** the approval, sudo and safety tests, golden files. **Tried.**

## 3. Tests (-675 lines in total, tried)

19 mutations of the production code were run against the merged tests. All 19 were caught.

### TD-T1. Slow tests

| Test | Before | After | Why |
|---|---|---|---|
| `TestArgsInALowWindow` | 6.9 s | 0.9 s | It pressed PgDn 60 times for each of 320 windows, also when everything fitted or the end was reached. It now stops at the last position. After that, more PgDn presses change nothing in the call, so the coverage is the same. |
| `TestApprovalPagesDoNotSkipLines` | 0.33 s | 0.01 s | It drew the screen 42 times per key; once is enough. |
| `TestReloadErrorFitsTheWindow` | 0.85 s | 0.79 s | The save list with 30 changed models is slow to draw. The fixture is now built once, which saves lines, not time. |
| `TestHugeArgIsDrawnFast` | 0.55 s | same | 1 MB arguments; keep |
| `TestSafetyWarningNeedsNoHigherWindow` | 0.57 s | same | 2,240 windows; keep |

The new loop in the first test must also stop when the window is too low (`!ap.low`). Without that check it never ends.

### TD-T2. Tests that another test already covers

| Removed | Kept test, and what it asserts |
|---|---|
| `TestApproval_Key5DenyContinue`, `_DownToFifthThenEnter`, `_EscAndKeys3And4`; `TestApprovalArrowDownDownEnterDenies`, `ArrowUpClampsAtZero`, `ArrowDownEnterAllowAlways`, `ArrowToSteerEntersSteerMode` | `TestApprovalKeys`, with five new rows: outcome, saved rule and steer text for each key sequence. `TestApprovalArrowDownChangesSelection` keeps the check of the marker |
| `TestApproval_MenuLabels` | `TestApprovalTwoColumns`: the same labels with their numbers. Golden file `with_approval_prompt`: the order |
| `TestSudo_AllowOpensPasswordStage` | `TestSudo_PasswordStageAcceptsAllKeys`: no answer yet, and every typed key is in the password |
| `TestSudo_ArrowEnterOpensPasswordStage`, `TestSudo_DialogShowsError` | `TestSudo_EmptyPasswordShowsError`, which now opens the field with Enter and checks the screen |
| `TestSudoPasswordOnly_OpensDialogAtOnce` | `TestSudoPasswordOnly_EnterReplies`: the first typed text is the password |
| second half of `TestSudoPasswordOnly_DialogHint` | `TestSudo_DialogRender`: the same key line |
| `model_selector_test.go` (5 tests) | `TestModelMarksCurrentNameWithControls`: the active model is first and marked, although its name sorts last. `TestModelSelectorIsClean`: names shown, Enter gives the real name. `TestSelectListEnterCallsOnSelect`: Down then Enter. `TestSessionBrowserCancel`: the same promoted `SetOnCancel` |
| `TestSelectListSetQueryFilters` | `TestSessionBrowserSetQuery`: the match is shown, the others are not |
| `TestEditFooter` | `TestEditIntValidation`: the same footer check after Enter |
| `TestSettingsEditorEscCloses` | `TestEscLayers`: Esc with nothing pending closes |
| `TestConfigSlashOpensEditor` | the new `openConfig` helper checks this for every test that uses it |
| `TestConfigEditReturnReloadError` | `TestReloadNotices` "hand edit error": the text. `TestConfigEditReturnNoChange`: the return from the editor counts as a hand edit |
| `TestConfigWizard_InitialStep`, `_Render_ShowsWireOptions` | `TestConfigWizard_FullFlow`, which gains both checks |

### TD-T3. Merges into tables and shared set-up

- `TestAllowAlwaysOption` replaces five tests of the "always" label, of key 2 and of key `e`. It checks key `e` in every row, which only one test did before.
- `TestWizardSaveMerges` replaces eight `TestSave*` tests of the wizard.
- `TestConfigWizard_DenylistPatterns`, `TestSelectListDeleteConfirmation`, `TestSudo_CacheOnSkipsDialog`, `TestPreviewEditNoMatch` (the `dupl` hit), `TestHelpOverlay_Scroll`, `TestHelpNamesKeysAndCommands` and `TestSessionBrowserRender` each take in one to four near-copies. The last one now also checks the row and the exact age.
- `TestReloadPartialSaveNotice` becomes a row of `TestReloadNotices`; `TestRenameNotOfferedForUntouched` joins the delete test.
- Set-up: `toConfirm(w)` replaces the copies of the filled wizard, `wizardAtDenylist` those of the denylist step, `openConfig` the `/config` set-up, and `f.save()` the repeated Ctrl+S and Enter. `currentObj` was a copy of `testObject`. `longCommand()` replaces two builders.
- `approval_deny_test.go`, `model_selector_test.go` are gone.

## 4. Bugs or behaviour changes found

- **TD-B1. `/config` can crash gohome.** After "Discard unsaved changes and open $EDITOR? y", `discard()` (`settings_editor_save.go:115`) puts the old values back but leaves the screen and the cursor. If there are now fewer rows, `scrollTo` (`settings_editor_render.go:95`) reads past the end: `index out of range [20] with length 20`.
  - Way 1: open a model, `n`, type a new name, Enter, go to the last row, Ctrl+E, `y`. The model screen now shows a model that does not exist.
  - Way 2: add two models, go to the last row, Ctrl+E, `y`.
  - Both were reproduced through `Model.Update` and `View` in the original code. The real program was not started.
  - Fix: at the end of `discard()`, call `closeModel()` when the model screen is open, and limit the cursor to the last row (4 lines). Tried in `tui-dialogs-fix`: both ways pass, the related editor, model, snapshot and flowchart tests pass, and the random editor runs no longer reach the state (5 did before). It needs its own test.
- **TD-B2. Small.** The save list of `/config` looks up each field of each changed model from the top of the file. With 30 changed models a frame takes about 25 ms (estimated from the test time). With a few models it does not matter. Read only.

## 5. Checked and left alone

- **Wizard and settings editor on one field table:** they share the file functions, the text field, the name check and the URL check. The wizard adds a question, descriptions, "keep current" and an order of steps for 19 settings. Moving that into `config/fields.go` would put wizard text into the config package and need a second kind of row. `buildStep` and `keepFor` stay flat, as decided before.
- **The budget check** (`checkBudget` against `ResolveThinking`): the wizard checks before a model config exists, with its own message.
- **The settings editor files:** 8 production files with 1,730 lines in all, each about one thing. Merging them removes nothing.
- **Footers:** the panel drops keys by priority, the settings editor wraps them on more lines. Different on purpose, and frames would change.
- **Scrolling:** panels and the save list share `scrollState`. The help text moves by one line, the editor follows its cursor, and the select list centres it. One shared scroller would need a mode for each.
- **Three text inputs** (bubbles `textinput`, `lineInput`, the prompt editor): replacing one changes keys or cursor movement.
- **`optionSections`:** two layouts in one function of 77 lines. A split needs six parameters per part and moves lines only.
- **`newCallPreview`:** one case per tool, reads well.
- **`renderApprovalOverlay` clearing the scroll limits:** needed, because the panel can be built twice in one frame.
- **`pathSection` drawing the short path twice:** `addNote` changes the slice, so the two must be separate.
- **nil checks for the editor callbacks:** production always sets them, but many tests do not.
- **`TestSafetyLowWindow` and `TestSafetyWarningNeedsNoHigherWindow`:** similar loops, but one checks what is visible and the other compares with and without a warning.
- **Question and background menu tests:** no overlap found that is worth a change.
