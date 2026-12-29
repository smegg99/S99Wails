// examples/s99app/app.cue
name:        "sample-app"
title:       "Sample"
product:     "Sample Desktop"
description: "Shows what s99app makes from an app.cue"
publisher:   "Example"
copyright:   "Copyright (c) 2026 Example"
license:     "MIT"
homepage:    "https://example.com/sample"
identity:    "com.example.sample"
section:     "utils"
menu: {
	genericName: {en: "Sample program", pl: "Przykładowy program"}
	keywords:    {en: ["demo", "template"], pl: ["szablon"]}
	categories:  ["Utility"]
}

icons:   "icons"
version: "backend/version/version.go"
build:   ["bash", "scripts/build.sh"]
generated: {
	files:   ["backend/client.gen.go"]
	trees:   ["backend/icons"]
	ignored: ["frontend/bindings"]
}

ownModules: ["example.com/engine"]
windowTest: {
	stub:    "stub"
	request: "GET /api/info"
	writes:  [".config/sample-app/config.json"]
}
