// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package agent

import "flag"

// olderFlags takes the words an older version understood and this one has
// no use for, so that a service whose command line was written by that
// version still starts. --no-compliance turned off the checks of a
// machine's security settings, which no version makes any more.
func olderFlags(f *flag.FlagSet) {
	f.Bool("no-compliance", false, "does nothing: taken so that a service an older version installed with it still starts")
}
