# Fix SSH Form Resize for Small Terminals

> **For Hermes:** Use subagent-driven-development skill to implement this plan task-by-task.

**Goal:** Make the SSH session form fit within the terminal height so the top fields are always visible.

**Architecture:** `renderFormView()` renders 40+ lines unconditionally. On a small terminal (e.g. 20 rows), the terminal's alternate screen scrolls to show the LAST lines written (where the cursor lands), pushing the top fields (Alias, Hostname, ENDPOINT section) off screen. Fix: clamp the output to `m.height` lines so the form always fits and starts from the top.

**Tech Stack:** Go, Bubble Tea, lipgloss

---

## Root Cause

`renderFormView()` (`view.go:276`) ignores `m.height` entirely. It renders all content: main panel (5 sections, ~25 lines) + sidebar (title+hint+fields+actions+status+delete, ~12-15 lines) + help bar (1 line) + appStyle padding (2 lines) = ~40+ lines total.

Bubble Tea writes this to the alternate screen (`tea.WithAltScreen()`). On a 20-row terminal:

1. Output starts at row 1 — top of form visible initially
2. Writing continues past row 20 — terminal scrolls to keep cursor visible
3. Final cursor position is at line ~40
4. Terminal viewport shows lines 21-40 (BOTTOM half)
5. Lines 1-20 (the form fields the user needs!) are scrolled off the top
6. Alternate screen has no scrollback — user is stuck

The fix: at the end of `renderFormView()`, clamp the output to `m.height` lines so the entire output fits. The terminal won't scroll, and the top (with the form fields) stays visible.

---

### Task 1: Clamp form output to terminal height

**Objective:** Truncate `renderFormView()` output to `m.height` lines so it doesn't cause terminal scrolling

**Files:**
- Modify: `view.go:276-313` (renderFormView)

**Step 1: Clamp the final output**

In `renderFormView()`, replace the return statement at line 313:

```go
help := "\n" + renderFormHelp()
return appStyle.Render(content + help)
```

with:

```go
help := "\n" + renderFormHelp()
out := appStyle.Render(content + help)

// Clamp to terminal height so the top of the form stays visible.
// Without this, output taller than the terminal causes the alternate
// screen to scroll to the bottom, hiding the form fields.
if m.height > 0 {
    lines := strings.Split(out, "\n")
    if len(lines) > m.height {
        lines = lines[:m.height]
        out = strings.Join(lines, "\n")
    }
}
return out
```

This ensures the rendered output never exceeds the terminal height.

**Step 2: Add `strings` import if not already present**

Check `view.go` imports — `strings` should already be imported (used elsewhere in the file).

**Step 3: Build and verify**

```bash
go build ./...
```

**Step 4: Run existing tests**

```bash
go test ./... -count=1
```

Expected: all tests pass. Some tests may need their height expectations updated.

**Step 5: Commit**

```bash
git add view.go
git commit -m "fix: clamp form output to terminal height so top fields stay visible"
```

---

### Task 2: Add test for form fitting on small terminals

**Objective:** Verify the form output never exceeds terminal height

**Files:**
- Modify: `model_test.go`

**Step 1: Write test**

```go
func TestFormFitsOnSmallTerminal(t *testing.T) {
    m := newTestModel(t)
    m.width = 80
    m.height = 20
    m.state = stateForm
    out := m.renderFormView()

    lines := strings.Count(out, "\n") + 1
    if lines > m.height {
        t.Errorf("form output %d lines exceeds terminal height %d", lines, m.height)
    }

    // Top fields should be visible (not scrolled off)
    stripped := ansi.Strip(out)
    if !strings.Contains(stripped, "ENDPOINT") {
        t.Error("ENDPOINT section should be visible")
    }
    if !strings.Contains(stripped, "Alias") || !strings.Contains(stripped, "Hostname") {
        t.Error("top fields (Alias/Hostname) should be visible")
    }
}
```

**Step 2: Run test**

```bash
go test -run TestFormFitsOnSmallTerminal -v
```

Expected: PASS — output clamped to 20 lines

**Step 3: Write test for large terminal (no clamping)**

```go
func TestFormFullOnLargeTerminal(t *testing.T) {
    m := newTestModel(t)
    m.width = 100
    m.height = 50
    m.state = stateForm
    out := m.renderFormView()

    // On a large terminal, all content should be present
    stripped := ansi.Strip(out)
    for _, want := range []string{"ENDPOINT", "AUTH", "ADVANCED", "ORGANIZATION", "METADATA", "Ctrl+T"} {
        if !strings.Contains(stripped, want) {
            t.Errorf("section %q missing on large terminal", want)
        }
    }
}
```

**Step 4: Run all tests**

```bash
go test ./... -count=1
```

**Step 5: Commit**

```bash
git add model_test.go
git commit -m "test: form fits on small terminal, full on large"
```

---

### Task 3: Build and manual verification

**Objective:** Rebuild and test

**Step 1: Build**

```bash
go build -o assho .
```

**Step 2: Manual verification**

- [ ] Run `./assho`, press `a` to add session at 80×24
- [ ] Verify top fields (Alias, Hostname, User, Port) are visible
- [ ] Verify the form doesn't overflow past terminal bottom
- [ ] Resize to 80×40 — more of the form should be visible
- [ ] Tab through fields — focus follows
- [ ] Press Ctrl+T — test status appears

**Step 3: Commit if changes needed**

---

## Files Likely to Change

- `view.go:276-313` — clamp output in `renderFormView`
- `model_test.go` — new height tests

## Tests / Validation

- `TestFormFitsOnSmallTerminal` — lines ≤ height, top fields visible
- `TestFormFullOnLargeTerminal` — all sections present on large screen
- All existing tests continue to pass

## Risks, Tradeoffs

- **Risk**: Clamping truncates the sidebar/help on very small terminals. Acceptable tradeoff — the form fields are the priority.
- **Future**: Could add key-based scrolling within the clamped viewport if needed.
