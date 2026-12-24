# Owner review of the open decisions

> **Active Decision (2026-12-12):** Mefamex answered 11 questions about logs, reconnect timing, failover, platforms, startup, portals, language, naming, NerveDispatch, agent permissions and technical layout.  
> **Scope / Impact:** defaults in `internal/config`, `internal/logx`, `internal/state`, `internal/flow`, launchers, `plugin.yaml`, roadmap in `docs/TODO.md`.  
> **Status:** Answered. Items 1, 2, 3 and 7 shipped in v0.3.0; item 8 shipped on 2026-12-24 as `max_recovery_attempts` (with `max_retries` alias); v0.4.0 shipped; only the language option and item 9 remain planned.

One file holds all 11 answers because they came in one message. The questions are translated and shortened from the Turkish chat; "Raw Answer" is verbatim, typos included. If one of these decisions changes later, give it its own file here and link it from the entry.

---

## History (newest first)

### [2026-12-12] - Eleven questions, answered in chat (22:10 +03:00)

| # | Topic | Answer | State |
| :--- | :--- | :--- | :--- |
| 1 | Log files (S9) | A, limits by size and count | Done, v0.3.0 |
| 2 | Reconnect timing (S10) | A, longer pauses | Done, v0.3.0 |
| 3 | Automatic backup network (S3, V2) | B, on | Done, v0.3.0 |
| 4 | Windows and macOS (S4, V3) | A, experimental | In force |
| 5 | Start without a command (S6, V6) | A, read-only | In force |
| 6 | Login page networks (V11) | A, keep | In force |
| 7 | Language (V7) | A, English for now | Done, v0.3.0; option planned |
| 8 | Name of `max_retries` (V8) | B, later | Done (`max_recovery_attempts`, alias `max_retries`, 2026-12-24) |
| 9 | NerveDispatch (V10) | Not now | After wifiSentinel is finished |
| 10 | opencode permissions (V1) | A, keep | In force |
| 11 | Technical layout (S2, S5/V4, V5, V9, V12) | All fine | In force |

#### 1. How should the log files be split?
- **Options:** A (recommended): two files per day, one short and one with every check; delete after 14 days. B: one file per day. C: one file per topic. D: keep the single rotating file.
- **Raw Answer:** "A (14 gün değil belli bir boyut ve belli bir dosya adedince silinsin."
- **Decision:** A, but old files are deleted by total size and file count, not by age.
- **Applied:** 50 MiB or 60 files in total (numbers chosen by the agent). See [logging](../features/logging.md).

#### 2. Should a network rest for 5 minutes after the first failed reconnect?
- **Options:** A (recommended): retry with short pauses first (2, 4, 8 ... s); the 5 minutes start after 3 failures. B: keep it.
- **Raw Answer:** "2 saniye çok az değil mi... evet A şıkkı daha uygun ama 2 4 saniye çok kısa sanki"
- **Decision:** A, with longer pauses.
- **Applied:** 10, 20, 40 ... s, up to `max_backoff_sec` (numbers chosen by the agent). See [recovery-ladder](../features/recovery-ladder.md).

#### 3. Should switching to a backup network be on by default?
- **Options:** A (recommended): off, because it could use a phone hotspot without the user noticing. B: on.
- **Raw Answer:** "B"
- **Decision:** On by default.
- **Applied:** with protection for the reason behind A: metered networks and networks with auto-connect off are used only if listed in `priority`; login pages are left only with `portal_failover_enabled` (both added by the agent). See [failover](../features/failover.md).

#### 4. Are Windows and macOS still "experimental"?
- **Options:** A (recommended): yes, until verified on real devices. B: remove the label for Windows now. C: publish Linux only.
- **Raw Answer:** "A (issue'lar veya pr'lar geldikçe kontrol ederiz. mesela bugünki yusufyasincelik'in bilgisayarı windows'du"
- **Decision:** They stay experimental; check as issues and PRs arrive. See [platform-order](./platform-order.md).

#### 5. What happens when the program is started without a command?
- **Options:** A (recommended): show a read-only summary; the launcher starts the protection. B: start the protection directly.
- **Raw Answer:** "ana program sade kalsın. launcher diye oluşturduk ya zaten. dediğin gibi A seçeneği böyle kalsın. çünkü biz bu wifiSentiel'i bir eklenti olarak da kullanırız"
- **Decision:** A. The main program stays plain because it is also used as a plugin.

#### 6. How should networks with a login page be treated?
- **Options:** A (recommended): at most one DHCP renewal, then wait for the login; never cut the connection. B: reconnect once if it stays broken for long.
- **Raw Answer:** "A"
- **Decision:** Keep it. See [portal-grace](../features/portal-grace.md).

#### 7. Which language does the program use?
- **Options:** A (recommended): everything in English, including the last Turkish launcher line. B: add a Turkish language option.
- **Raw Answer:** "A (peki cihazın varsayılan ayarlarına göre dlli seçse. ileride dil seçeneği de getiririz. bunu dikkatlice programlamamız gerekiyor yani gerçekten kritik iş ve dikkatli şekilde tüm programı değiştirmemiz gerekiyor. büyük bir iş dil seçeneği getirmek) şimdilik hepsi ingilizce olsun"
- **Decision:** English for now. Later a language option that follows the system language; plan it carefully first (`docs/TODO.md` Backlog).

#### 8. Should `max_retries` get a clearer name?
- **Options:** A (recommended): keep the name. B: a clearer name, and the old one keeps working.
- **Raw Answer:** "B (ama ileride yaparız. bugün yapmayalım. tüm programı tarayıp dikkatlice yapmamız gerekiyor evet)"
- **Decision:** B, later, after a scan of the whole program.
- **Applied (2026-12-24):** canonical name is now `max_recovery_attempts` (`WIFISENTINEL_MAX_RECOVERY_ATTEMPTS`); `max_retries` (`WIFISENTINEL_MAX_RETRIES`) remains accepted as a compatible alias.

#### 9. How does NerveDispatch connect to wifiSentinel?
- **Options:** A (recommended): commands and JSON only, no open port. B: add a web interface or API to wifiSentinel.
- **Raw Answer:** "nerveDİspatch'e şimdilik dokunmayalım. biz wifiSentiel tamamen bittiğinde bakarız bağlama işine. ama tabiki de mevcut durumu bilmesi lazım nerveDispatch'in de yani sonuçta eklenti olarak eklesek de nerveDispatch'den kontrol edebileceğiz biz wifiSentiel'i"
- **Decision:** No work on the connection until wifiSentinel is finished. Then NerveDispatch must be able to read the state and control wifiSentinel. The answer does not choose between A and B; the current commands stay until then.

#### 10. What may opencode do?
- **Options:** A (recommended): write code locally; push, merge and release are reviewed and done by the orchestrator. B: opencode may push too.
- **Raw Answer:** "A"
- **Decision:** Keep it.

#### 11. Is the technical layout fine?
- **Question:** v0.1.0 release deleted; `Makefile` instead of `justfile`; commands like `run`, `status`, `logs` with the old spellings still working; no `.env.example`; `internal/cli` instead of `commands/`.
- **Options:** A (recommended): all fine. B: name the objection.
- **Raw Answer:** "tamam."
- **Decision:** All fine.

- **Asked By:** Agent (Claude), in chat, 2026-12-12 21:42 +03:00
- **Decided By:** Mefamex
- **Status:** Active
