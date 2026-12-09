# replace-run

> **Active Decision (2026-12-09):** Add explicit last-run-wins replacement for wifisentinel `run`; reuse shipped double-click launchers; preserve ordinary `run` reject-not-kill unless separately changed.  
> **Scope / Impact:** `wifisentinel run`, `wifisentinel run --replace`, shipped Windows/macOS/Linux launchers, single-instance lock, cancellation + persistence, packaging + docs + tests.  
> **Status:** Proposed target; **not implemented**.  
> **Implementation spec:** [`docs/superpowers/specs/2026-12-09-last-run-wins-replace-run-design.md`](../superpowers/specs/2026-12-09-last-run-wins-replace-run-design.md)

---

## History (newest first)

### [2026-12-09] - Last-run-wins replace + separate double-click starter

- **Question:** What if, when the program is run again while another sentinel is active, the newly launched run stops the existing process and takes its place? Can we provide a separate double-click file in releases, in addition to the main app, that starts the process visibly in a terminal? What do we recommend?
- **Options:**
  - A: Keep current `ErrAlreadyRunning`; user stops old manually.
  - B: Add `wifisentinel run --replace`; plain `run` stays strict; rewire shipped launcher.
  - C: Change every plain `wifisentinel run` to auto-replace.
  - D: Add `restart` / `restart-in-place`; restart original process at original location.
  - E: Hard kill old by PID; or ship a new raw `.exe` wrapper instead of reusing shipped `.cmd` / `.command` / `.desktop`.
- **Decision:** Choose **B**: `wifisentinel run --replace`, **last-run-wins**, **graceful stop only**, **atomic single instance**. The newly invoked replacement waits for old shutdown + lock release; it does not allow overlap. Reuse shipped `wifisentinel.cmd`, `wifisentinel.command`, `wifisentinel.desktop`, and Linux `wifisentinel-launcher.sh`; rewire launcher `run` → `run --replace`. No separate `wifisentinel-start`, raw `.exe`, `restart`, hard kill, or **restart-in-place**. Plain `wifisentinel run` retains `ErrAlreadyRunning`; ordinary no-args `wifisentinel` remains read-only. Last run replaces **which process is running**, not which original directory/exe/args/env is restored. Current invocation config/env applies; per-user config/state/log/lock paths remain. Concurrent replacements require serialized ordering; do not claim exact wall-clock ordering unless implemented + tested. Replacement does not silently erase persisted recovery state. Because current `rec.RateLimiter` is in-memory, implementation must test + preserve hourly rate-limit safety across replacement or explicitly revise docs + obtain approval. This doc updates docs only; no code for this feature has been added yet.
- **Rationale:** User wants only one sentinel; two processes would block/interfere; accidental duplicate starts should not require finding `restart`; last run should win; process killing would risk unrelated process + skipped cancellation + restoration + persistence; separate launcher should make replacement automatic. Currently shipped launchers already are a separate file from main app but call `run`, not `run --replace`. Scoped `run --replace` preserves backwards compatibility; global auto-replace would break existing `ErrAlreadyRunning` contract + `TestDaemonSingleInstance`. Recommendation only until implementation verifies all concurrency + shutdown details.
- **Raw Answer:** Verbatim excerpts, Turkish:
  > “benim amacım aynı anda 2 tane senitel çalışmasın birbirinin işini engellerler. en son çalıştırılan da ilkini sonlandırıp onun yerini alsın istiyorum.”
  
  > “Son kullanıcı gidip restarta çift tıklamaz. bunu da tahmin edebiliyorum.”
  
  > “2 tane dosya olacak 1. uygulamaAnaKodları -> bu bizim asıl uygulamamız. şu anki hali yani 2. çift tıklarayarak süreci arayüzlü(terminal arayüzünde yani kullanıcı görecek aktif olduğunu) şekilde başlatan bir dosya daha”
  
  > “tamam kodlamadan md dosyalarını tamamen güncelle. hedefini amacını net ve açıkça adım adım belirle. testleri yapmayı unutma. çok dikkatli ve farklı farklı bakış açılarıyla yaptığın şeyleri yeniden kontrol et. istersen gecici md dosyaları falan da oluşturabilirsin masaüstüne. işin bitince silersin. kodladıktan sonra tekrar güncelle. daha sonra da yeni release'i çıkarabilirsin. dist'i de temiz tut eskilerini kaldır.”
- **Decided By:** Developer requested outcome; agent chose recommended mechanism; explicit `run --replace` scope is proposed until confirmed. **Update 2026-12-09 20:53:** after the agent recommended B (20:49), Mefamex answered "tamam kodlamadan md dosyalarını tamamen güncelle" - the direction (B) is accepted for documentation; coding comes after the contributor PRs (`docs/TODO.md` item 12). **Docs-only**; implementation not approved/started by this record.
- **Status:** Active proposed decision; **not implemented**.
- **Conflicts / Supersession:** Does not erase S6. S6 remains historically **no-args read-only + launchers call `run`** currently; target after implementation would update shipped launchers to `run --replace`, not change no-args. S6's `replace-run` revision points here. Does not conflict with repo plain `run` single instance because replacement requires explicit `--replace`. Does not relax recovery safety, rate limits, `machine.json`, `runtime.json`, cancellation restoration, single-instance locking, `SafeSSID`, or cross-platform constraints.
- **Verification Required:** See spec Phase 1 tests + Phase 5 verification + Phase 6 multi-perspective recheck + Phase 7 release. Before marking implemented, run `gofmt`, `go vet` Linux/Windows/Darwin, `go test -race`, full tests, `make check`, `make verify`, concurrent real-process replacement, graceful shutdown + restoration, shipped launchers, clean `dist`, release checksums + archive inspection. No verification output in this docs-only record.
- **Scratch:** Temporary review file outside repo on Desktop; remove when docs review completes. Not part of repo/release.
