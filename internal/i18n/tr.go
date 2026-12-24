package i18n

// trCatalog holds the Turkish message catalog.
// Key sets and fmt verb sequences must match enCatalog (enforced by TestCatalogParity).
var trCatalog = map[string]string{
	"common.yes":         "evet",
	"common.no":          "hayır",
	"common.none":        "yok",
	"common.unset":       "(ayarlanmadı)",
	"common.unknown":     "bilinmiyor",
	"common.auto":        "otomatik",
	"lang.name":          "Türkçe",
	"lang.auto":          "otomatik (sistem dilinden algıla)",
	"lang.en":            "İngilizce",
	"lang.tr":            "Türkçe",
	"lang.resolved_info": "dil: %s (etkin: %s)",
	"common.error_fmt":   "hata: %s",
	"common.count_items": "%d öge",
}
