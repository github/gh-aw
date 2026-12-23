package setup

import _ "embed"

//go:embed pi-detection/package.json
var PiDetectionManifest []byte

//go:embed pi-detection/package-lock.json
var PiDetectionLock []byte
