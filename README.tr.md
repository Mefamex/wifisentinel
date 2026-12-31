# WiFi Sentinel

**🇬🇧 [English](./README.md)** · **🇹🇷 Türkçe**

|              |                                                                                 |
| ------------ | ------------------------------------------------------------------------------- |
| **Yazar**    | [Mehmet Akif AKKOÇ (Mefamex)](https://github.com/Mefamex)                        |
| **Web**      | [https://mefamex.com](https://mefamex.com)                                      |
| **Lisans**   | MIT                                                                             |
| **Oluşturma**| 2026-12-08                                                                      |
| **Güncel**   | 2026-12-28                                                                      |
| **Teknoloji**| Go 1.27+; CGO_ENABLED=0 tek binary                                              |
| **Platform** | Linux (doğrulanmış); Windows, macOS (deneysel); amd64 + arm64                  |
| **Durum**    | Erken geliştirme (v0.x); bkz. [CHANGELOG](./CHANGELOG.md)                        |
| **Şablon**   | [mfmx-project-conventions](https://github.com/Mefamex/mfmx-project-conventions) |

**WiFi Sentinel** Wi-Fi bağlantısını dikkatli, sınırlı kurtarma ile ayakta tutar. Katmanlı kontroller (L2 bağlantı, L3 IP, L7 internet + DNS); captive portal; kurtarma merdiveni (bağlantı yoksa: `connect` → `disconnect_connect` → `cycle_radio`; internet yoksa: `renew_dhcp` → `connect` → `cycle_radio`); kayıtlı diğer ağlara `failover`/`failback`. Şifre girişi yok, sınırsız döngü yok. Programı sen başlatırsın; servis değildir, oturum açılınca kendiliğinden başlamaz.

> **Oturum başlangıcı (geliştirici veya AI ajanı):** `docs/` altındaki belgeleri sırayla oku. [`docs/TODO.md`](./docs/TODO.md), [`docs/ASK.md`](./docs/ASK.md), [`docs/NOTES.md`](./docs/NOTES.md). Tek özellik için [`docs/features/README.md`](./docs/features/README.md)'teki ilgili tek dosya. `docs/NOTES.local.md`. Kurallar [`docs/standards/`](./docs/standards/).

---

## 1. Mimari ve Önizleme

```text
   probe (ölçer) -> state (karar verir) -> recover (uygular) -> wifi.Adapter
   flow = probe -> state.Observe -> recover.Execute -> runtime.json + logs
   status --json, paths --json
```

**Terminalde** (`wifisentinel run`):

```text
WiFi Sentinel 0.12.4 - checking every 15 s - Ctrl+C to stop

20:46:07  INFO   Network in use: Ev
20:46:07  OK     Internet works  Ev, -50 dBm
20:46:13  WARN   Wi-Fi connection lost; giving the system time to reconnect  Ev
20:46:23  WARN   Reconnecting  Ev, direct connect
20:46:33  OK     Internet is back after 20s  Ev, -50 dBm
● Online  Ev  -50 dBm  last check 20:46:48
```

En alttaki satır canlıdır, her kontrolde yenilenir. Ayrıntıların tamamı log dosyalarındadır.

**Captive portal:** yeni veya portal ağlarında yıkıcı eylemler durur. Bağlıyken portal işaretli ağa cooldown başına en çok bir `renew_dhcp`; asla `connect`, `disconnect_connect`, `reconnect_device`, `cycle_radio`. `portal_helper_status_cmd` (argv, kabuk yok) JSON `state`: `login_in_progress`, `portal_login_needed`, `captcha_required`, `login_failed`, `connected`, `disconnected`.

**Güvenlik:** per-SSID `cooldown`, üstel geri çekilme, `max_recovery_attempts` (eski ad `max_retries`), `max_actions_per_hour`, `max_radio_cycles_per_hour`, `slow_retry_sec`, `portal_grace_sec`. `modprobe -r`, `reboot`, otomatik `rfkill unblock`, otomatik BSSID roaming, portal şifresi, rastgele MAC, ölçülü/hariç failover **yok**.

---

## 2. Öne Çıkanlar

- Katmanlı L2/L3/L7; URL başına katı kontrol; `HTTP_PROXY` kullanılmaz, hep doğrudan; `probe` hiçbir şey değiştirmez. 
- DHCP yenile, yeniden bağlan, cihazı yeniden yönet, radyo kapat-aç; sınırlar. 
- `portal_grace_sec`, `portal_ssids`, `portal_helper_status_cmd`. 
- `failover` varsayılan açık: `max_recovery_attempts` kez bağlanamazsa veya internet düzelmezse görünen başka bir kayıtlı ağa geçer. Hariç tutulan ağlara geçmez; ölçülü veya otomatik bağlanması kapalı ağlara yalnız `priority` listesindeyse geçer; giriş sayfası bekleyen ağdan yalnız `portal_failover_enabled` açıksa ayrılır.
- IP alınamıyorsa failover: DHCP yenilemeleri ve yeniden bağlanma denemelerinden sonra (veya `portal_failover_enabled` açıkken portal ağında başarısız yenileme sonrası) başka bir kayıtlı ağa geçer.
- IPv6-only desteği: L3 kontrolü IPv4 veya genel unicast IPv6 adresini kabul eder.
- DNS-only atlama: DNS başarısız olup doğrudan IP erişimi (`1.1.1.1:443`, `8.8.8.8:443`, `[2606:4700:4700::1111]:443`, `[2001:4860:4860::8888]:443`) çalışıyorsa DNS/VPN uyarısı yazar, Wi-Fi kurtarma ve failover çalıştırmaz. 
- Senin seçimin önce gelir: kendin bağlandığın ağda kalınır, `ssid` ayarlı olsa bile. `ssid` ağına yalnız üst üste `offline_limit` başarısız kontrolden sonra ve o ağ menzildeyse dönülür; giriş sayfalı ağdan onun için hiç ayrılmaz. 
- `failback`: yalnız programın geçtiği yedek ağdan `ssid` ağına, boşsa ayrıldığı ağa geri döner; o ağ tekrar bozuldukça daha uzun bekler; `failback_stable_polls`, `failback_min_sec`. 
- **Öncelik:** WiFi Sentinel kendi ağ sırasını tutar (`priority set <ssid> 1` = ilk tercih, `priority remove`); bilgisayarın ağ ayarlarını değiştirmez. Bunu yalnızca `priority system <ssid> <değer>` ve `priority autoconnect <ssid> on|off` yapar (Linux; Windows deneysel, orada değer sıradaki yerdir, 1 = ilk).
- Linux / Windows / macOS (Linux doğrulanmış; diğerleri deneysel). 
- `env > YAML > varsayılan`; `WIFISENTINEL_*`; `settings show`, `settings set key value`, `settings set key=value`, `settings preset`, `settings init`, `settings keys`. 
- Hazır ayarlar `home`,`office`,`travel`,`aggressive`,`minimal`. 
- Terminalde kısa, okunur satırlar ve canlı durum satırı; `NO_COLOR` ayarlıysa veya çıktı terminal değilse renk yok. 
- Log `slog`, günde iki dosya (kısa + `--detail`), boyut ve adet sınırı, `SafeSSID`; `--detail` kesintinin olası nedenini yazar, bunun için kontrol başarısızken ağ geçidine, onun DNS sunucusuna, `1.1.1.1` ve `8.8.8.8` adreslerine kısa testler yapılır; `logs export --level standard|strict --yes`. 
- `status --json`, `paths --json`, `schema_version`, `untrusted_fields`. 
- **Wi-Fi güç tasarrufu:** program dokunmaz. `settings set disable_power_save true` ile kapatılır (Linux; Windows'ta yönetici olarak). Bu bilgisayarının ayarıdır ve program kapansa da öyle kalır.
- **Otomatik güncelleme (varsayılan açık):** resmi GitHub Release derlemelerinde `auto_update_enabled: true` olarak gelir. Yeni kararlı bir sürümü ilk gördükten sonra **72 saat (3 gün)** bekler, bu sürede `checksums.txt` SHA-256 özetini sabit tutar, arşiv SHA-256, birebir `version` ve yerleşik çevrimdışı `wifisentinel self-test` doğrulamalarını geçtikten sonra aynı terminalde 90 sn otomatik geri alma güvencesiyle geçiş yapar. Yerel derlemeler, `go install` ve paket yöneticisi kurulumları yalnızca haber verir. Kapatmak için: `wifisentinel settings set auto_update_enabled false`. **Kalan risk:** v0.7.0'da ayrı bir çevrimdışı imza anahtarı yoktur; ele geçirilmiş bir GitHub hesabı, token veya release iş akışı 72 saat içinde fark edilip silinmezse otomatik yayılabilir (ayrıntılar: [`docs/features/update.md`](./docs/features/update.md)).
- Tek örnek kilidi + işbirlikçi `run --replace` (son çalışan kazanır, zarif kapanış, zorla sonlandırma yok); `cooldowns`, portal ve saatlik hız sınırları kalıcı. 

---

## 3. Gereksinimler

- Go 1.27+; CGO kapalı. 
- **Linux:** NetworkManager (`nmcli`), `iw`, `rfkill`, `xdg-open`; root gerekmez. 
- **Windows:** `netsh`, `ipconfig`, `route`; Win11 24H2+ konum izni; yönetici yalnız adaptör/radyo eylemleri. 
- **macOS:** `networksetup`, `ipconfig`, `route`; macOS 14.4+ ağ adını gizleyebilir (`<redacted>`); program o durumda yalnızca uyarır: interneti denetlemez, hiçbir şeyi değiştirmez. 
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

`make install` depo içine `./config.yaml` de yazar; program onu okumaz. Kendi dosyası `wifisentinel settings init` ile oluşturulur (ya da `WIFISENTINEL_CONFIG` verilir).

Elle: `CGO_ENABLED=0 go build -trimpath ./cmd/wifisentinel/`, `wifisentinel help`.

---

## 5. Yapılandırma

- `config.example.yaml` izlenir; `config.yaml` / `WIFISENTINEL_CONFIG` yerel + gitignore. 
- `env` > `config.yaml` > varsayılan; `WIFISENTINEL_*`. Sır yok. 
- `settings show`, `--defaults`, `--json`; `settings keys`. 
- `settings set interval_sec 30`, `settings set interval_sec=30`, `settings set failover_enabled true`, `settings set exclude_ssids "A,B"`, `settings preset travel`. 
- Geçersiz anahtar/değer reddedilir; dosya değişmez; ipucu. 

**Senaryolar:** `home`, `office`, `travel`, `aggressive`, `minimal`. `travel`: yedek ağa geçiş, giriş sayfasından da (`portal_failover_enabled`), ve daha geç geri dönüş (`failback_stable_polls` 4, `failback_min_sec` 180); hotspot'ları `metered_ssids` listesine kendin ekle. Portal: `portal_ssids`, `portal_grace_sec`, `portal_helper_status_cmd`. Hotspot/ölçülü: `metered_ssids`. `home`: failover kapalı; diğerleri: açık. 

**En çok kullanılan ayarlar:**

| Ayar | Varsayılan | Ne yapar |
| --- | --- | --- |
| `ssid` | boş | Tercih edilen ağ; boş = o an kullandığın. Kendin bağlandığın başka ağ çalıştığı sürece korunur |
| `device` | boş | Wi-Fi cihazı; boş = kendisi bulur. Yanlış adı `wifisentinel doctor` bildirir |
| `interval_sec` | 15 | Kontroller arası saniye |
| `failover_enabled` | `true` | Bu ağ bozulunca başka kayıtlı ağa geçer |
| `portal_failover_enabled` | `false` | Giriş sayfası bekleyen ağdan da ayrılır |
| `exclude_ssids`, `metered_ssids` | boş | Yedek olarak hiç kullanılmayacak ağlar |
| `offline_limit` | 3 | Kurtarma başlamadan önceki üst üste başarısız internet kontrolü |
| `max_recovery_attempts`, `cooldown_sec` | 3, 300 | Ağ dinlenmeye alınmadan önceki deneme (10, 20, 40 sn ... arayla; `max_retries` eski ad olarak kabul edilir) |
| `log_max_total_bytes`, `log_max_files` | 50 MiB, 60 | Sınırlardan biri aşılınca en eski loglar silinir |
| `language` | `auto` | CLI ve terminal dili (`auto`, `en`, `tr`; ortam değişkeni `WIFISENTINEL_LANGUAGE`). JSON ve log dosyaları İngilizce kalır |
| `probes`, `connect_timeout_sec`, `dns_timeout_sec`, `http_timeout_sec` | dosyada | İnternet kontrol adresleri ve süre sınırları |

Bütün ayarların açıklaması: [`config.example.yaml`](./config.example.yaml).

**Yollar** (`wifisentinel paths`): Linux `~/.config/wifisentinel`, `~/.local/state/wifisentinel`, logs, `$XDG_RUNTIME_DIR`. Windows `%LOCALAPPDATA%`. macOS `~/Library/Application Support`, `~/Library/Logs`. 

**`max_recovery_attempts` (eski ad: `max_retries`):** aynı ağda **L7 kurtarma denemesi**; yedeğe geçmeden veya bekletmeden önceki başarısız bağlantı sayısı da budur; ortam değişkeni `WIFISENTINEL_MAX_RECOVERY_ATTEMPTS` (eski ad `WIFISENTINEL_MAX_RETRIES`); Bash `WIFI_L7_MAX_RECOVER`. 

**Bash→Go eşleme:** `WIFI_POLL`→`interval_sec`, `WIFI_L7_MAX_RECOVER`→`max_recovery_attempts` (eski ad `max_retries`), `WIFI_RSSI_WARN`→`rssi_warn_dbm`, `WIFI_KEEPALIVE`→`keepalive_sec`, `WIFI_LOG_MAX`→`log_max_bytes`, `WIFI_SENTINEL_CONFIG`→`WIFISENTINEL_CONFIG`, `WIFI_SENTINEL_LOG`→`WIFISENTINEL_LOG_PATH`, `WIFI_SSID`→`WIFISENTINEL_SSID`, `WIFI_DEVICE`→`WIFISENTINEL_DEVICE`. 

---

## 6. Komutlar

```
wifisentinel help [command]
wifisentinel version [--json] [--check]
wifisentinel doctor
wifisentinel run [--replace]
wifisentinel once
wifisentinel stop
wifisentinel probe [--json]
wifisentinel status [--json]
wifisentinel current [--json]
wifisentinel paths [--json]
wifisentinel reconnect
wifisentinel priority list [--json]
wifisentinel priority set <ssid> <sıra>
wifisentinel priority remove <ssid>
wifisentinel priority system <ssid> <değer>
wifisentinel priority autoconnect <ssid> on|off
wifisentinel settings show [--json] [--defaults]
wifisentinel settings set <key> <value> | key=value
wifisentinel settings preset [name|list]
wifisentinel settings init [--force]
wifisentinel settings keys [--json]
wifisentinel logs [--tail N] [--detail] [--json]
wifisentinel logs export [--level standard|strict] [--yes] [--out path]
wifisentinel open [config|logs|state|export]
wifisentinel self-test [--json]
wifisentinel update [--json] [--apply]
```

**Gizli aliaslar:** `--daemon`,`--once`,`--probe`,`--current`,`--version`,`-v`,`--help`,`-h`,`logs --export`,`settings --show`,`settings --edit key=value`,`settings --preset name`. 

**Yardım:** Her komuttan sonra `--help`, `-h` veya `help` yalnız yardımı gösterir, komutu çalıştırmaz. Bilinmeyen seçenek reddedilir (çıkış `2`). `wifisentinel settings` = `settings show`. 

**Argümansız:** salt okunur; `run`; çift tıklamada `Press Enter to close` bekler. 

**Çıkış kodları:** `0` tamam; `1` çalışma hatası; `2` hatalı kullanım; `3` Wi-Fi ve hedef yok; `4` zaten çalışıyor; `5` izin yok; `6` `stop` durduracak bir şey bulamadı. 

**Sinyaller:** SIGINT/SIGTERM ve (`nohup` ile başlatılmadıysa) terminalin kapanması (SIGHUP); `run` durur; kesilen radyo açılır; `stopped by signal`; kilit bırakılır; runtime kaydedilir. 

---

## 7. Güvenlik ve Kırmızı Çizgiler

- Ajanlar yalnız sahibinin açık onayıyla push, tag veya release işlemi yapar. 
- Git'e gizli bilgi, `plan.md`, `.env`, `config.yaml`, `*.local`, log, `docs/NOTES.local.md`, gerçek ağ adları. 
- Servis yok, oturum açılınca başlatma yok; bunun için komut veya dosya da yok. 
- `sudo`, `pkexec`, `doas` yok. `rfkill unblock wifi` yazılır, çalıştırılmaz. 
- Portal ağlarında yıkıcı kurtarma yok; tek `renew_dhcp`. 
- `modprobe -r`, `reboot`, `rfkill unblock`, BSSID roaming yok. 
- Portal girişi kullanıcının; şifre gönderilmez. 
- **Rastgele MAC:** portal ağlarında kapat. `keepalive_sec=0`. 
- **Ölçülü:** sistemin ölçülü gördüğü telefon hotspotları atlanır; garanti için `metered_ssids` listesine ekle (Windows ve macOS'ta gerekli). 
- **İmzasız:** SmartScreen `Daha fazla bilgi→Yine de çalıştır`; Gatekeeper sağ tık `Aç`; `chmod +x`. 
- **Güvenilmez alanlar:** SSID-kökenli alanlar `SafeSSID`; `untrusted_fields`. 
- Destek paketi `standard`/`strict`; önizleme + `--yes`. 

---

## 8. Proje Yapısı (Kök)

Tam yapı: [`docs/STRUCTURE.md`](./docs/STRUCTURE.md).

- [`cmd/wifisentinel/`](./cmd/wifisentinel/) - CLI giriş noktası.
- [`docs/`](./docs/) - Çalışma belgeleri (`TODO`, `TODO.DONE`, `NOTES`, `STRUCTURE`, `ASK`, `ASKED`, `features`, `standards`).
- [`internal/`](./internal/) - Çekirdek paketler (`cli`, `config`, `contract`, `flow`, `i18n`, `probe`, `diag`, `state`, `recover`, `selftest`, `supervisor`, `wifi`, `logx`, `lockfile`, `open`, `update`, `buildinfo`).
- [`launchers/`](./launchers/) - Platform başlatıcıları (Windows `.cmd`, macOS `.command`, Linux `.desktop` ve `.sh`).
- [`scripts/`](./scripts/) - Bakım ve hijyen betikleri (`check.sh`, `check-leaks.sh`, `live-priority-check.sh`).
- [`tools/build/`](./tools/build/) - Derleme yardımcı betikleri.
- [`go.mod`](./go.mod) - Go modül tanımı.
- [`go.sum`](./go.sum) - Go modül bağımlılık doğrulama özetleri.
- [`plugin.yaml`](./plugin.yaml) - Eklenti sözleşme bildirimi.
- [`.goreleaser.yaml`](./.goreleaser.yaml) - Sürüm derleme yapılandırması.
- [`Makefile`](./Makefile) - Geliştirici derleme, doğrulama ve dağıtım hedefleri.
- [`config.example.yaml`](./config.example.yaml) - Tüm ayarları açıklayan izlenen örnek yapılandırma.
- [`CHANGELOG.md`](./CHANGELOG.md) - Kullanıcıya yönelik sürüm geçmişi.
- [`LICENSE`](./LICENSE) - MIT lisans metni.
- [`README.md`](./README.md) - İngilizce README.
- [`.github/`](./.github/) - GitHub iş akışları ve depo yapılandırması.
- [`.githooks/`](./.githooks/) - Yerel Git kancaları.
- [`.gitignore`](./.gitignore) - Yok sayılan yerel ve derleme dosyaları.
- [`.gitattributes`](./.gitattributes) - Satır sonu ve Git dosya nitelikleri.

---

## 9. Lisans

[MIT](./LICENSE) - [Mehmet Akif AKKOÇ (Mefamex)](https://github.com/Mefamex)
