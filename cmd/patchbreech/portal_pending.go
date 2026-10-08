// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

// The updates that are pending across the fleet, read from the count the
// database keeps of them (pending_updates, schema step 9) where they were
// worked out from every device's list held in memory.

// pendingDisagree counts the rows in which the count the database keeps of
// the devices waiting for each update differs from one made afresh from
// every device's list. It is nought, and a test and "portal test-database"
// say so when it is not.
const pendingDisagree = `WITH fresh AS MATERIALIZED (
		SELECT u.provider, u.name, u.available, count(*) AS devices
		FROM device_updates u JOIN devices d ON d.id = u.device_id AND NOT d.revoked
		WHERE u.available <> '' AND u.blocked = ''
		GROUP BY 1, 2, 3)
	SELECT count(*) FROM (
		(SELECT provider, name, available, devices FROM pending_updates EXCEPT SELECT provider, name, available, devices FROM fresh)
		UNION ALL
		(SELECT provider, name, available, devices FROM fresh EXCEPT SELECT provider, name, available, devices FROM pending_updates)) differing`
