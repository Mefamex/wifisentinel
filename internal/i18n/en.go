package i18n

// enCatalog holds the canonical English message catalog.
// Phase 2 and Phase 3 populate logx and cli keys here.
var enCatalog = map[string]string{
	"common.yes":         "yes",
	"common.no":          "no",
	"common.none":        "none",
	"common.unset":       "(unset)",
	"common.unknown":     "unknown",
	"common.auto":        "auto",
	"lang.name":          "English",
	"lang.auto":          "auto (detect from system)",
	"lang.en":            "English",
	"lang.tr":            "Turkish",
	"lang.resolved_info": "language: %s (resolved: %s)",
	"common.error_fmt":   "error: %s",
	"common.count_items": "%d items",
}
