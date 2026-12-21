package main

// smokeScenes is the fixed synthetic fixture catalog, never the private-world
// catalog and never a filesystem path. Help and validation share the same list.
var smokeScenes = []string{
	"farm", "seeds", "market", "mira", "chest", "pen",
	"quest", "crops", "herd", "pair", "courier", "inventory",
	"bag", "calendar", "draft", "prep", "pickup", "prefs",
	"contrast", "health", "health-review", "rehome", "terrain", "map",
	"chores", "walk-route", "choreflag", "town-art", "town-art-hc", "pens",
	"trees", "studio", "studio-clean", "studio-weather", "studio-clear", "favor",
	"stories", "pantry", "compost", "compost-scraps", "errands", "errands-best",
	"market-outlook", "land-plan", "festival", "festival-plaza", "festival-bench", "town-corners",
	"weather-clear", "weather-cloudy", "weather-rain", "weather-snow", "weather-winter-clear", "weather-dawn",
	"weather-dusk", "weather-night", "weather-lanterns", "weather-town-clear", "practice", "practice-field",
	"practice-neighbor", "daybook", "daybook-summary", "focus", "focus-next", "focus-stale",
	"guide-vi", "guide-large", "guide-market", "guide-save", "controls", "controls-town",
	"transplant", "transplant-source", "transplant-moved", "profile", "profile-picker", "cultivated-field",
	"town-lanes", "pen-yard", "terrain-spring", "terrain-summer", "terrain-autumn", "terrain-winter",
	"terrain-hc", "courier-breakfast", "courier-specialty", "market-spare", "market-buyback", "courier-deed",
	"bedtime", "bedtime-final", "pantry-pickup", "pantry-pickup-review", "courier-forecast", "animal-last-slot",
}

func knownSmokeScene(scene string) bool {
	if scene == "" { // default to ordinary farm
		return true
	}
	for _, name := range smokeScenes {
		if scene == name {
			return true
		}
	}
	return false
}
