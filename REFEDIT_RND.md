# Editing reference data: people, studios, characters, dubs, makers

How members edit and extend the reference data (PEOPLE_RND) with the same history, merging, premoderation and undo as settings (BACKLOG §5).

Русская версия: [REFEDIT_RU_RND.md](REFEDIT_RU_RND.md). Backlog: [BACKLOG.md](BACKLOG.md), epic 3, §5, §7, §8.

## 1. Design

```mermaid
flowchart LR
    F["edit form<br/>version = N"] --> P{"right<br/>(§3)"}
    P -->|"no"| X["403"]
    P -->|"premoderation"| Q["RefRev pending<br/>(entity unchanged)"]
    P -->|"directly"| M{"version<br/>still N?"}
    M -->|"yes"| A["entity v N+1<br/>+ RefRev applied<br/>in one event"]
    M -->|"no"| G["merge by fields<br/>(as §5)"]
    G -->|"conflict"| C["409, form<br/>on the current version"]
    G -->|"no conflict"| A
    Q --> MOD["premoderation:<br/>merge onto the current state"] --> A
    A --> U["undo of an edit<br/>= a new RefRev"]
```

| decision | why |
|---|---|
| a separate `RefRev` record, not fields in `Revision` | `Revision` stores `Title` snapshots by type; reference data needs snapshots of five kinds. `RefRev` stores the entity kind, the key and snapshots as JSON — setting history and its tests stay untouched |
| every reference entity has its own `Version` field | the same optimistic locking as a setting: a stale form is merged field by field instead of overwriting someone else's edit |
| the entity and its `RefRev` are one journal event (`refedit`) | as `edit` for settings (§1): after a crash there is never a changed person without a history record |
| the field registry is a generic `fieldset[T]` | one piece of code for `changed` / `merge` / `diffRows` across six kinds; the setting registry moves onto it in a separate step without changing behaviour |
| the slug does not change | the slug is the key and the address; Character, Dub and Credits refer to it (PEOPLE_RND §1); a rename changes the name, not the address |
| no deletion | deletion breaks references and filmographies; this epic covers only editing and creation (BACKLOG, epic 3) |
| references are checked on write and on approval | a premoderated edit may refer to a person that is gone by the time of approval — `ErrBadRef`, the edit is not accepted |

## 2. What can be edited

| kind | fields | record key | where |
|---|---|---|---|
| Person | name, original name, year of birth, country, roles, biography | slug | `/p/{slug}/edit`, `/p/{slug}/history`, `/p/new` |
| Studio | name, kind, year founded, country, description | slug | `/studio/{slug}/edit`, `…/history`, `/studio/new` |
| Character | name, description, original performer | slug | `/c/{slug}/edit`, `…/history`, `{setting}/characters/new` |
| Dub | studio, kind (`dub` / `voiceover`), the "voice × character" cast as one field | ID | `/dub/{id}/edit`, `…/history`, `{setting}/dubs/new` |
| Credits | author, director, writer, composer, producer, studio — each as a separate field | setting ID | `{setting}/credits/edit`, `{setting}/credits/history` |

- References to a person and a studio are picked from a list (`<datalist>` by name, the form sends the slug); an unknown name is a field error, not a new record.
- A dub cast is one field for merging: two edits of the same dub's cast conflict, an edit of the studio and of the cast do not.
- A new slug is made from the original name by transliteration (as for settings); if taken — suffix `-2`, `-3`.

## 3. Who edits

```mermaid
flowchart TB
    subgraph G["shared reference data"]
      PS["Person, Studio"]
    end
    subgraph T["belongs to a setting"]
      CH["Character, Dub, Credits"]
    end
    PS --> R1["contribute right:<br/>1 — with premoderation, 2 — directly<br/>(as the “Open” preset)"]
    CH --> R2["the setting's edit right:<br/>its preset, the draft's author (§5)"]
    PS --> U1["undo: edit_all"]
    CH --> U2["undo: edit_all or the setting's lead (§7)"]
```

| action | Person, Studio | Character, Dub, Credits |
|---|---|---|
| edit | `contribute` ≥ 1; premoderation if < 2 | as a setting edit: `perm.CanEdit` by its preset |
| create | the same; with premoderation the record appears after approval | the same as a setting edit |
| undo | `edit_all` | `edit_all` or the active lead of the setting (§7) |
| visibility | everyone | as the setting: for a draft — its author and staff |

Verified and trusted members edit reference data with premoderation, staff — directly. This repeats the "Open" preset and needs no new right in the matrix.

## 4. Store

```mermaid
flowchart LR
    W["web: CommitRef(kind, key, entity, expectVersion, rev)"] --> L["mu.Lock"]
    L --> V{"version matches,<br/>references intact?"}
    V -->|"no"| E["ErrStale / ErrBadRef"]
    V -->|"yes"| J["refedit event:<br/>{kind, entity, rev}"] --> AP["apply: decodeRef by kind<br/>+ RefRev"]
```

- `RefRev`: ID, kind (`person` / `studio` / `character` / `dub` / `credits`), key, author, type (`create` / `edit` / `undo`), status (`pending` / `applied` / `rejected`), fields, snapshots before and after (`json.RawMessage`), base version, `undo_of`, moderation.
- Entity `nil` — only the revision is written (a suggestion for premoderation).
- An old snapshot and journal are read: `Version` defaults to 0, the `RefRevs` map is created in `newState`.

## 5. Order of work

| step | what | commit |
|---|---|---|
| 1 | `fieldset[T]`: changed / merge / diff; the setting registry moves onto it | `[chore] edits: generic field registry` |
| 2 | store: `Version` for reference data, `RefRev`, the `refedit` event, `CommitRef`, queries | `[feat] refedit: …` + `[test]` |
| 3 | web: Person and Studio — edit, create, history, undo | `[feat]` + `[test]` |
| 4 | web: Character, Dub, Credits — by the setting's right | `[feat]` + `[test]` |
| 5 | admin: reference edits in "Premoderation" | `[feat]` + `[test]` |
| 6 | browser 1024 / 375, measurements, BACKLOG §, English versions | `[docs]` |

## 6. Checks and measurements (27.11.2026)

All steps of §5 are done; commits `c18c678` … `85e5f51`.

| what | how | result |
|---|---|---|
| store | `go test ./internal/store -run CommitRef` | create, a repeated create → `ErrConflict`, a stale version → `ErrStale`, a broken reference → `ErrBadRef`, a pending edit does not change the record; everything survives the journal and the snapshot |
| people | `go test ./internal/web -run RefEditPerson` | guest — sign-in / 403; verified — to premoderation; staff — directly; a stale form is merged by fields, the same field — 409; field validation; undo by staff only; a new slug when names coincide |
| setting-bound | `go test ./internal/web -run RefEditTitleBound` | the "staff only" preset closes a character; a maker's name becomes a slug, an unknown one — 422; a character and a dub are created; undo of makers — by the lead, not by a trusted member without the lead role; for a draft — 404 |
| premoderation | `go test ./internal/web -run RefModeration` | approval on top of a later staff edit (merge), a conflict does not overwrite, rejection, a repeated approval — 404, creation through moderation, a slug taken by approval time — a message |
| mutations | "Open" rights → "everyone", undo → "any trusted member", merge → "overwrite" | each is caught by its own test |
| whole project | `go test ./...`, `go vet ./...` | 33 tests, all pass; vet without findings |
| writing an edit | `CommitRef` benchmark with fsync, 3 × 200 edits, Windows 11, SSD | 0.8–1.5 ms per edit; ~0.7 KB of journal per edit of a small person (record + two snapshots) |
| page time | 20 requests in a row, `dur` from the server log | edit forms, histories, "Premoderation" — median 4–6 ms, range 0–12 ms (the Windows clock gives zeros) |
| browser | live server, signed in as the test admin | edit of "First Frost" makers → the setting block updated → undo from the history restored the director; the dub form shows the setting's characters, an unknown voice — 422 with a clear error |
| 375 px | 11 pages (forms, histories, premoderation, setting, search) in a 375 px frame | no horizontal scroll; search chips scroll inside their own row, as in the mockup |

Found during checks and fixed: the message after editing makers was not shown — `?m=` stood after `#credits` (`185e7e5`); the new dub form heading lacked the setting name (`85e5f51`).

Not verified: by screenshots (the browser pane was hidden — checks by page text and sizes); deleting records is absent by design (§1).
