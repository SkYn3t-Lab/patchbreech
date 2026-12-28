// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

// Package docs holds the one document the program serves.
package docs

import _ "embed"

// OpenAPI describes the portal's API, in OpenAPI 3.1. The portal answers
// it at /api/v2/openapi.json.
//
//go:embed openapi.json
var OpenAPI []byte
