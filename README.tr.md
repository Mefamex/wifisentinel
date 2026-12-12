# WiFi Sentinel

**🇬🇧 [English](./README.md)** · **🇹🇷 Türkçe**

|              |                                                                                 |
| ------------ | ------------------------------------------------------------------------------- |
| **Yazar**    | [Mehmet Akif AKKOÇ (Mefamex)](https://github.com/Mefamex)                        |
| **Web**      | [https://mefamex.com](https://mefamex.com)                                      |
| **Lisans**   | MIT                                                                             |
| **Oluşturma**| 2026-12-08                                                                      |
| **Güncel**   | 2026-12-12                                                                      |
| **Teknoloji**| Go 1.27+; CGO_ENABLED=0 tek binary                                              |
| **Platform** | Linux (doğrulanmış); Windows, macOS (deneysel); amd64 + arm64                  |
| **Durum**    | Erken geliştirme — günlük kullanım için henüz hazır değil; `docs/ASK.md`.      |
| **Şablon**   | [mfmx-project-conventions](https://github.com/Mefamex/mfmx-project-conventions) |

**WiFi Sentinel** Wi-Fi bağlantısını dikkatli, sınırlı kurtarma ile ayakta tutar. Katmanlı kontroller (L2 bağlantı, L3 IP, L7 internet + DNS); captive portal; kurtarma merdiveni (`renew_dhcp` → `connect` → `reconnect_device` → `cycle_radio`); opsiyonel `failover`/`failback`. Şifre girişi yok, sınırsız döngü yok.

> **Oturum başlangıcı (geliştirici veya AI ajanı):** `docs/` altındaki belgeleri sırayla oku. [`docs/TODO.md`](./docs/TODO.md), [`docs/ASK.md`](./docs/ASK.md), [`docs/NOTES.md`](./docs/NOTES.md). Tek özellik için [`docs/features/README.md`](./docs/features/README.md)'teki ilgili tek dosya. `docs/NOTES.local.md`. Kurallar [`docs/standards/`](./docs/standards/).

---

## 1. Mimari ve Önizleme

```text
   probe (ölçer) -> state (karar verir) -> recover (uygular) -> wifi.Adapter
   flow = probe -> state.Observe -> recover.Execute -> runtime.json + logs
   status --json, paths --json
```

**Captive portal:** yeni veya portal ağlarında yıkıcı eylemler durur. Portal işaretli ağa cooldown başına en çok bir `renew_dhcp`; asla `connect`, `disconnect_connect`, `reconnect_device`, `cycle_radio`. `portal_helper_status_cmd` (argv, kabuk yok) JSON `state`: `login_in_progress`, `portal_login_needed`, `captcha_required`, `login_failed`, `connected`, `disconnected`.

**Güvenlik:** per-SSID `cooldown`, üstel geri çekilme, `max_retries`, `max_actions_per_hour`, `max_radio_cycles_per_hour`, `slow_retry`, `portal_grace`. `modprobe -r`, `reboot`, otomatik `rfkill unblock`, otomatik BSSID roaming, portal şifresi, rastgele MAC, ölçülü/hariç failover **yok**.

---

## 2. Öne Çıkanlar

- Katmanlı L2/L3/L7; URL başına katı kontrol; `probe` hiçbir şey değiştirmez. 
- DHCP yenile, yeniden bağlan, cihazı yeniden yönet, radyo kapat-aç; sınırlar. 
- `portal_grace`, `portal_blocked`, `portal_ssids`, `portal_helper_status_cmd`. 
- `failover` (isteğe bağlı); `exclude_ssids`, `metered_ssids`, `priority`, `cooldown`. 
- `failback` histerezis; `failback_stable_polls`, `failback_min_sec`. 
- `priority list`, `priority set`. 
- Linux / Windows / macOS (Linux doğrulanmış; diğerleri deneysel). 
- `env > YAML > varsayılan`; `WIFISENTINEL_*`; `settings show`, `settings set key value`, `settings set key=value`, `settings preset`, `settings init`, `settings keys`. 
- Hazır ayarlar `home`,`office`,`travel`,`aggressive`,`minimal`. 
- Log `slog`, rotasyon 2MB×5, `SafeSSID`; `logs export --level standard|strict --yes`. 
- `status --json`, `paths --json`, `schema_version`, `untrusted_fields`. 
- `update`, `version --check`, `update_check_enabled`; kendini güncellemez. 
- Tek örnek kilidi + işbirlikçi `run --replace` (son çalışan kazanır, zarif kapanış, zorla sonlandırma yok); `cooldowns`, portal ve saatlik hız sınırları kalıcı. 

---

## 3. Gereksinimler

- Go 1.27+; CGO kapalı. 
- **Linux:** NetworkManager (`nmcli`), `iw`, `rfkill`, `xdg-open`; root gerekmez. 
- **Windows:** `netsh`, `ipconfig`, `route`; Win11 24H2+ konum izni; yönetici yalnız adaptör/radyo eylemleri. 
- **macOS:** `networksetup`, `ipconfig`, `route`; macOS 14+ `<redacted>` + konum izni + imzalı app; düşük `L3/L7` modu. 
- Gizli bilgi repoya girmez. 
- Başlatıcılar `.cmd`, `.command`, `.desktop`. 

---

## 4. Kurulum ve Hızlı Başlangıç

### 4.1 Terminal bilmeyen kullanıcılar

1. **Windows:** `wifisentinel_*_windows_*.zip`, aç, `wifisentinel.cmd`. SmartScreen: `Daha fazla bilgi` → `Yine de çalıştır`. 
2. **macOS:** `wifisentinel_*_darwin_*.tar.gz`, aç; `wifisentinel.command` sağ tık → `Aç`, veya `xattr -d com.apple.quarantine`. `chmod +x`. 
3. **Linux:** `wifisentinel_*_linux_*.tar.gz`, aç; `chmod +x wifisentinel-launcher.sh wifisentinel`; `wifisentinel.desktop`, veya `./wifisentinel-launcher.sh`. `Başlatmaya izin ver`. 
4. Argümansız → salt okunur özet. `wifisentinel doctor`, `wifisentinel run [--replace]`. Çift tıklama başlatıcıları çalışan eski örneği zarifçe değiştirmek için `run --replace` kullanır. `settings init`, `settings set`, `settings preset`.

### 4.2 Geliştiriciler

```bash
git clone https://github.com/Mefamex/wifisentinel
cd wifisentinel
make install
make run
make verify
make build
make dist
```

---

## 5. Yapılandırma

- `config.example.yaml` izlenir; `config.yaml` / `WIFISENTINEL_CONFIG` yerel + gitignore. 
- `env` > `config.yaml` > varsayılan; `WIFISENTINEL_*`. Sır yok. 
- `settings show`, `--defaults`, `--json`; `settings keys`. 
- `settings set interval_sec 30`, `settings set interval_sec=30`, `settings set failover_enabled true`, `settings set exclude_ssids "A,B"`, `settings preset travel`. 
- Geçersiz anahtar/değer reddedilir; dosya değişmez; ipucu. 

**Senaryolar:** `home`, `office`, `travel`, `aggressive`, `minimal`. `travel`: `failover`, `metered`, `exclude`, `priority`. Portal: `portal_ssids`, `portal_grace`, `portal_helper_status_cmd`. Hotspot/ölçülü: `metered_ssids`. 

**Yollar** (`wifisentinel paths`): Linux `~/.config/wifisentinel`, `~/.local/state/wifisentinel`, logs, `$XDG_RUNTIME_DIR`. Windows `%LOCALAPPDATA%`. macOS `~/Library/Application Support`, `~/Library/Logs`. 

**`max_retries`:** aynı ağda **L7 kurtarma denemesi**; bağlantı failover eşiği `max_retries`; `+2` kaldırıldı; Bash `WIFI_L7_MAX_RECOVER`. 

**Bash→Go eşleme:** `WIFI_POLL`→`interval_sec`, `WIFI_L7_MAX_RECOVER`→`max_retries`, `WIFI_RSSI_WARN`→`rssi_warn_dbm`, `WIFI_KEEPALIVE`→`keepalive_sec`, `WIFI_LOG_MAX`→`log_max_bytes`, `WIFI_SENTINEL_CONFIG`→`WIFISENTINEL_CONFIG`, `WIFI_SENTINEL_LOG`→`WIFISENTINEL_LOG_PATH`, `WIFI_SSID`→`WIFISENTINEL_SSID`, `WIFI_DEVICE`→`WIFISENTINEL_DEVICE`. 

---

## 6. Komutlar

```
wifisentinel help [command]
wifisentinel version [--json] [--check]
wifisentinel doctor
wifisentinel run [--replace]
wifisentinel once
wifisentinel probe [--json]
wifisentinel status [--json]
wifisentinel current [--json]
wifisentinel paths [--json]
wifisentinel reconnect
wifisentinel priority list [--json]
wifisentinel priority set <ssid> <rank>
wifisentinel settings show [--json] [--defaults]
wifisentinel settings set <key> <value> | key=value
wifisentinel settings preset [name|list]
wifisentinel settings init [--force]
wifisentinel settings keys
wifisentinel logs [--tail N]
wifisentinel logs export [--level standard|strict] [--yes] [--out path]
wifisentinel open [config|logs|state]
wifisentinel update [--json]
```

**Gizli aliaslar:** `--daemon`,`--once`,`--probe`,`--current`,`--version`,`-v`,`--help`,`-h`,`logs --export`,`settings --show`,`settings --edit key=value`,`settings --preset name`. 

**Argümansız:** salt okunur; `run`; `Kapatmak için Enter`. 

**Çıkış kodları:** `0`,`1`,`2`,`3`,`4`,`5`. 

**Sinyaller:** SIGINT/SIGTERM; `run` durur; kesilen radyo açılır; `stopped by signal`; kilit bırakılır; runtime kaydedilir. 

---

## 7. Güvenlik ve Kırmızı Çizgiler

- Ajan uzaktan push/tag/force/release silmez. 
- Git'e gizli bilgi, `plan.md`, `.env`, `config.yaml`, `*.local`, log, `docs/NOTES.local.md`, istenmeyen SSID. 
- `sudo`, `pkexec`, `doas` yok. `rfkill unblock wifi` yazılır, çalıştırılmaz. 
- Portal ağlarında yıkıcı kurtarma yok; tek `renew_dhcp`. 
- `modprobe -r`, `reboot`, `rfkill unblock`, BSSID roaming yok. 
- Portal girişi kullanıcının; şifre gönderilmez. 
- **Rastgele MAC:** portal ağlarında kapat. `keepalive_sec=0`. 
- **Ölçülü:** `metered_ssids`, `exclude_ssids`. 
- **İmzasız:** SmartScreen `Daha fazla bilgi→Yine de çalıştır`; Gatekeeper sağ tık `Aç`; `chmod +x`. 
- **Güvenilmez alanlar:** SSID-kökenli alanlar `SafeSSID`; `untrusted_fields`. 
- Destek paketi `standard`/`strict`; önizleme + `--yes`. 

---

## 8. Proje Yapısı (Kök)

- `cmd/wifisentinel/`, `internal/`, `docs/`, `launchers/`, `packaging/`, `scripts/`, `tools/build/`
- `plugin.yaml`, `.goreleaser.yaml`, `Makefile`, `config.example.yaml`, `CHANGELOG.md`, `LICENSE`, `README.md`, `README.tr.md`
- `.gitignore`, `.gitattributes`, `.githooks/`

---

## 9. Lisans

[MIT](./LICENSE) — [Mehmet Akif AKKOÇ (Mefamex)](https://github.com/Mefamex)
