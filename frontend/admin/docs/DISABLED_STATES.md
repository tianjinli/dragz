# Disabled & Invalid States Design Spec (Personal Center & Global Components)

**English** | [中文](DISABLED_STATES_CN.md)

This spec applies to admin consoles, SaaS multi-tenant systems, and personal centers. It
standardises how disabled and invalid data is displayed, interacted with, and handled across
lists, detail pages, forms, selectors, tag groups, and navigation components.

It serves as the single source of truth for UI design, frontend development, backend API
design, and test acceptance.

## 1. Terms & State Definitions

Clarify each state up front — never treat all unavailable data as one generic "disabled" state.

| State    | Backend state            | Meaning                                        | Recommended label    |
| -------- | ------------------------ | ---------------------------------------------- | -------------------- |
| Active   | `enabled = true`         | Fully usable                                   | No suffix shown      |
| Disabled | `enabled = false`        | Deliberately deactivated by admin or user      | 已停用 / Inactive       |
| Expired  | Judged by validity period | Past its valid-until date                     | 已过期 / Expired        |
| Suspended | Separate business state  | Temporarily restricted (risk control, arrears…) | 已冻结 / Suspended     |
| Pending  | Judged by effective time | Not yet effective                              | 未生效 / Pending        |
| Deleted  | Soft delete or hard delete | Entity removed                               | 已删除 / Deleted        |

Notes:

1. `enabled = false` maps uniformly to "Disabled" — never mix it with Expired or Suspended.
2. Expired / Suspended must be judged independently by business logic.
3. Deleted ≠ disabled; deleted data follows its own history strategy: **soft-deleted** entities
   appear only in historical echo and recycle-bin contexts, rendered as `Name · Deleted`;
   **hard-deleted** entities must never be name-looked-up from their (gone) records — keep names
   and links via snapshots or history tables (see §6.3).
4. State labels must match the backend's actual state; never infer state from "the API returned
   nothing".

### State Precedence (overlapping states)

An entity may be in several unavailable states at once (e.g. disabled + expired). Show only
**one primary-state suffix**, chosen by:

```
Suspended > Expired > Pending > Disabled
```

Secondary states are explained on the detail page — never render `Name · Inactive · Expired`.

### State Field Contract

Frontends render state suffixes from a contract agreed with the API:

- Responses must carry the entity's state field (`enabled` / `status`), optionally `stateReason`
  (why suspended, when disabled).
- Frontends must **not** infer state from indirect signals (greyed options, empty responses).
- Echoed historical data must carry a **live** state field, never a stale cached one (§6.5).

## 2. Core Design Principles

### 2.1 Keep data, never lose history

Disabled or invalid entities retain business value.

- Preserve historical links and required entity info.
- Existing associations must not be auto-cleared when an entity is disabled.
- When echoing historical data, the entity's name and current state must be retrievable.
- Never expose raw database IDs, blank placeholders, or wrong names.
- Whether historical links may be removed is decided by business rules.

### 2.2 Block new links; allow sensible maintenance

Distinguish create, edit, and historical echo:

- Creating links: never select Disabled, Expired, or Pending entities.
- Editing links: keep the historical echo of already-linked disabled entities.
- Removing links: allowed when business rules permit.
- Re-linking: disabled entities can never be chosen as a new target.
- Submission: the backend must re-validate entity state — never rely on frontend option filtering.

### 2.3 Clear state, restrained visuals

- Every disabled state needs explicit text; **the state suffix is mandatory, grey colour is only a
  visual aid**.
- Visual de-emphasis must not harm readability.
- Never convey state by colour alone.
- Use neutral grey for ordinary disabling.
- Reserve warning colours for Suspended and other attention-demanding states.
- Don't pile extra icons, hints, or actions onto each disabled row.

### 2.4 Stay globally consistent

The same state uses the same name, colour, and expression everywhere.

Preferred formats:

- English: `Name · Inactive`
- Chinese: `名称 · 已停用`
- Others: `Name · Expired` / `Name · Suspended` / `Name · Pending` / `Name · Deleted`

Active entities carry no state text at all.

## 3. Lists & Personal Center

Choose a presentation based on volume, nature, and frequency of use.

| Mode              | Rule                                              | Best for                        |
| ----------------- | ------------------------------------------------- | ------------------------------- |
| Mixed, disabled last | Live items first, disabled items at the end     | Small datasets needing full display |
| Collapsed         | Show live items by default; entry to expand disabled | High-frequency ops, tight space |
| Status filter     | All / Active / Disabled filters                   | Large datasets needing management |
| Separate invalid zone | Live and invalid data in separate sections    | Assets with restore/renew actions |

Selection rules:

1. Personal center and small linked datasets: prefer mixed list with disabled items last.
2. Tag groups: live tags first, disabled tags last.
3. Large datasets: collapse or filter; don't let the page grow indefinitely.
4. Assets needing restore / renew / appeal may use a separate invalid zone.
5. Hide invalid data only when security or compliance truly demands it.

### 3.1 Personal Center

Example — a user's linked positions:

**Job Positions**

- Sales Manager
- Business Development
- Customer Support · Inactive

Rules:

- Active positions display normally.
- Disabled positions keep their name plus a state suffix.
- Multiple positions flow horizontally and wrap.
- Active positions first, disabled positions last.
- Never mark all positions disabled because one is.
- The personal center offers no direct "enable position" action.

Permissions in the personal center (positions, departments, roles) follow actual business
permissions and org relations — not the entity's own enabled flag alone.

## 4. Single-Entity Lists & Tag Groups

### 4.1 Single-Entity Lists

Applies to positions, departments, roles, accounts, API keys, etc.

**Display rules:**

- Active entity: plain text.
- Disabled entity: name + state suffix.
- Expired / Suspended / Pending / soft-Deleted entities: pick the primary state per §1 precedence
  and append its suffix.

Examples:

| English                   | 中文         |
| ------------------------- | ---------- |
| Sales Manager             | 销售经理       |
| Sales Manager · Inactive  | 销售经理 · 已停用 |
| Sales Manager · Expired   | 销售经理 · 已过期 |
| Sales Manager · Suspended | 销售经理 · 已冻结 |
| Sales Manager · Pending   | 销售经理 · 未生效 |
| Sales Manager · Deleted   | 销售经理 · 已删除 |

**Visual rules:**

- Disabled states use neutral grey text; keep it clearly legible, never too low-contrast.
- Grey is only a visual aid — the state suffix text is the mandatory carrier of the state.
- No forced strikethrough (soft-deleted echo may use it if the business decides so).
- No forced greyscale on avatars, icons, or logos.
- No forced dashed borders or overlays.
- Don't change the list layout because one item is disabled.

### 4.2 Tag Groups

Applies when one cell or card shows multiple linked entities (positions, skills, roles,
permission groups).

**Uniform rules:**

1. Live tags first, disabled tags last.
2. Disabled tags append the state text directly after the name.
3. No nested standalone state Badge inside a tag.
4. No extra disabled icons or strikethrough.
5. Tag styling stays uniform; the state text and neutral colour express the difference.

Example:

**Job Positions**

`Sales Manager`　`Business Development`　`Customer Support · Inactive`

**Many tags:**

- Prefer automatic wrapping.
- For fixed-height table rows, use ellipsis + expand.
- Never merge disabled tags into a bare count that hides the specific entities.
- If using `+N` folding, full names and states must remain viewable.

**Edit mode:**

- Historically linked disabled tags may remain echoed.
- Removing historical links is allowed per business rules.
- Removing a link is not the same as enabling the entity.
- Disabled tags must not be re-added as new links.

## 5. Global Interactive Components

### 5.1 Select / Dropdown

**Create scenario:**

- Show only available data by default.
- Disabled data is not selectable.
- If the business wants users to see history, disabled options may be listed but must be clearly
  marked and blocked from selection.

**Edit scenario:**

- Existing disabled links must echo correctly.
- Historical options use the unified format: `Name · Inactive`.
- Disabled options cannot be re-selected.
- When links may be removed, keep the remove action.
- If the component can't retain disabled historical options, use a separate echo mechanism.

Example:

| Option                      | Interaction                       |
| --------------------------- | --------------------------------- |
| Sales Manager               | Selectable                        |
| Business Development        | Selectable                        |
| Customer Support · Inactive | Not selectable; historical echo only |

Note: don't block selection by grey text or cursor alone — set the component's real disabled
state.

### 5.2 Multiple Select

- Existing disabled items keep their historical echo.
- State text appended directly after the name.
- No extra state Badge wrapper.
- Removing historical links allowed per business rules.
- Disabled entities cannot be re-selected.
- On submit, the backend distinguishes preserved historical links from new ones.

### 5.3 Table

- Live and disabled data may coexist.
- Disabled rows carry a clear state marker.
- Don't hide disabled rows by default; filtering is a business decision.
- Disabled records never automatically lose access to historical details.
- Edit / enable / delete actions follow state and permission rules.
- Batch actions: rows that don't qualify have their checkbox **disabled in the frontend**, and the
  backend still validates every submitted row — both layers are mandatory.

### 5.4 Tabs / Segmented

- If a tab represents an operable business object, block related actions once disabled.
- If a tab is only a viewing entry for historical categories, disabling the data must not block
  viewing.
- Unavailable tabs must state the reason.
- Deep links to unavailable pages are still validated (permission + state) by the backend.
- Don't blanket-redirect all disabled tabs; show history or guide back per business needs.

**Security boundary:**

- Redirects are only for "data unavailable but an alternative entry exists"; they must **never
  mask permission or state validation failures**.
- Backend response semantics must be distinguished: no permission → 403; missing resource or
  retired module → 404; entity state forbids the action → 409/422 with a business error code.
  Frontends render different messages accordingly — never show everything as "disabled".

### 5.5 Tree / Cascader

- Disabled nodes cannot be new link targets.
- Historical path echo keeps full node names and states.
- A disabled parent does not automatically imply disabled children — that's a business decision.
- If the business says a disabled parent affects children, compute the effective state explicitly.
- Never lose an existing path because a node became unselectable.

### 5.6 Sidebar & Navigation

- Menu visibility follows menu permissions, user permissions, and business scope.
- Don't apply ordinary data-disabled rules to system navigation.
- Menus whose permission was revoked follow permission rules.
- Disabled business modules that still need history exposure should offer a read-only entry.
- The backend performs the final check for unauthorized or unavailable resources.

## 6. Edge Cases & Data Compatibility

### 6.1 Historical Echo

Any historically linked data must echo correctly in edit pages.

Frontend and backend together must guarantee:

- Historical link IDs survive.
- Entity names are retrievable.
- Current entity state is retrievable (and live).
- Historical links are distinguishable from new links.
- Default filtering of disabled data never breaks historical display.

API options:

1. Normal query APIs return only available data.
2. Historical-link APIs additionally return linked disabled data.
3. Edit-detail APIs return the complete historical links.
4. Business-dependent `include_disabled` query parameters.

**Selection rules:**

- Edit scenarios prefer options 2 / 3 (dedicated, single-purpose APIs); `include_disabled` is a
  fallback only.
- If one list page serves both "create-time source" and "edit-time echo", split it into two
  queries instead of overloading one API with both semantics.
- Echo APIs **must carry state fields** for disabled data; frontends render the `· Inactive`
  suffix from them — never hardcode it.

### 6.2 Active Entity Disabled by an Admin

When an entity the user is actively using gets disabled:

- The frontend detects the change on next state sync or API validation.
- Restricted operations depending on it must not continue.
- If other usable entities exist, guide a switch per business rules.
- If none exist, show a clear empty state.
- Read-only access to history follows permissions and business rules.
- Provide an explicit notice that the entity was disabled.

Empty-state template:

- English: `No active {resource} available. Please contact your administrator.`
- Chinese: `当前暂无可用{资源名}，请联系管理员分配。`

Example (positions): `No active positions available. Please contact your administrator.`

### 6.3 Deleted Data

- Deleted and disabled entities must be distinguished.
- Soft-deleted entities appear only in historical echo / recycle-bin contexts as
  `Name · Deleted`, and are never new link targets.
- Hard-deleted entities with surviving business records keep names and links via snapshots,
  history tables, or other reliable mechanisms.
- Never look up historical names from physically deleted records.
- If history is truly unrecoverable, show "record unavailable" explicitly — never a raw ID.

### 6.4 Mobile Adaptation

- Never rely on hover as the only way to show info.
- State text must be directly visible.
- Details on demand via tap-triggered Popover, dialog, or bottom sheet.
- Tag groups wrap automatically or fold sensibly.
- Limited space is never an excuse to hide all invalid info.

### 6.5 State Changes & Concurrency

- Frontend-displayed state is never the final business truth.
- The backend re-validates entity state on every submission.
- Concurrent edits by admin and user must not overwrite valid historical links.
- After a state change, update affected pages and caches promptly: on successful submit,
  **force-refresh** affected lists and selectors; cross-page consistency relies on polling or
  push (implementation is project-specific, but the floor is: the next page that edits the
  entity reads live state).
- Echoed historical data must carry live state — never stale cache (so an expired entity is not
  still shown as "Inactive" in an edit page).
- Failed submissions get clear business-level messages.

## 7. Permissions & Actions

Disabled state and user permission are different dimensions — never conflate them.

| Action                | Disabled-entity handling                    |
| --------------------- | ------------------------------------------- |
| View history          | Allowed per permission                      |
| Create links          | Blocked                                     |
| Re-link               | Blocked                                     |
| Keep historical links | Allowed                                     |
| Remove historical links | Allowed per business rules                |
| Edit entity           | Per permission and state rules              |
| Re-enable             | Only users with the right permission        |
| Delete entity         | Per historical dependencies and business rules |

Special notes:

1. A disabled entity does not mean its history is unviewable.
2. A disabled entity does not mean all related data must be hidden.
3. Removing a link does not delete the entity.
4. Re-enabling is an admin action, never automatic from a personal center.
5. The backend performs the final permission, state, and link validation.

## 8. Design & Engineering Acceptance

Every feature touching disabled/invalid data must pass at least:

### UI Display

- [ ] Active states carry no extra state text.
- [ ] State labels for Disabled / Expired / Suspended / Pending / Deleted are accurate.
- [ ] Chinese and English labels stay consistent.
- [ ] Overlapping states show one primary suffix per the precedence order.
- [ ] Disabled states use a unified neutral colour; suffix text is mandatory, colour is auxiliary.
- [ ] Tag groups put live items first, disabled items last.
- [ ] No duplicate expression of the same state (Badge + text + icon).
- [ ] Tag groups wrap and fold sensibly.

### Interaction

- [ ] Disabled / Expired / Pending entities are unselectable when creating.
- [ ] Edit pages echo historically disabled entities correctly.
- [ ] Disabled entities cannot be re-linked.
- [ ] Historical links can be removed per business rules.
- [ ] Batch actions block unqualified rows in the frontend and still validate in the backend.
- [ ] Pages update correctly after state changes.

### Data Handling

- [ ] Historical link IDs survive.
- [ ] Historical entity names are retrievable.
- [ ] Normal queries and echo queries have clear separate responsibilities (edit prefers dedicated
      APIs; `include_disabled` is a fallback).
- [ ] Echo APIs return live state fields; suffixes are rendered from them, not hardcoded.
- [ ] Default filtering never loses historical info.
- [ ] The backend re-validates entity state on submit.
- [ ] Deleted data has its own history strategy (soft-delete echo / hard-delete snapshot).
- [ ] No raw, unrecognisable database IDs reach the frontend.

### Permissions & Security

- [ ] Disabled state and user permissions are judged independently.
- [ ] Frontend disabling never replaces backend permission checks.
- [ ] No-permission and entity-disabled are correctly distinguished (403 / 404 / 409·422).
- [ ] Re-enable and delete operations pass permission checks.

---

## 9. Unified Summary

| Item                  | Unified spec                                                |
| --------------------- | ----------------------------------------------------------- |
| Active                | Name only                                                   |
| Disabled              | Name · Inactive                                             |
| Expired               | Name · Expired                                              |
| Suspended             | Name · Suspended                                            |
| Pending               | Name · Pending                                              |
| Deleted (soft-delete echo) | Name · Deleted                                         |
| Overlapping states    | Suspended > Expired > Pending > Disabled; one primary suffix |
| Ordinary disabled colour | Neutral grey (auxiliary; suffix text is mandatory)       |
| Suspended / anomaly colour | Warning colour by risk level                           |
| State field contract  | API carries `enabled`/`status` (+ `stateReason`); no frontend inference |
| Dropdown              | Append state text; block interaction                        |
| Personal center       | Keep historical data; append state text                     |
| Tag groups            | Live first, disabled last                                   |
| Historical data       | Keep ID, name, and state                                    |
| Create links          | Never select disabled entities                              |
| Edit links            | Keep historical echo                                        |
| Remove links          | Allowed per business rules                                  |
| Empty state           | `No active {resource} available. Please contact your administrator.` |
| Final validation      | The backend decides                                         |

**Core principles: keep history, block new links, maintain sensibly, make states transparent,
frontend and backend stay consistent.**
