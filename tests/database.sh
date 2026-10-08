# A database for each portal a test starts. This file is read by the tests,
# not run:
#
#   PB=/path/to/patchbreech
#   . "$(dirname "$0")/database.sh"
#   pb_database
#
# The portal keeps everything in PostgreSQL, so a test that starts one needs
# a database for it. PATCHBREECH_TEST_DATABASE names a server the tests may
# make databases on, as
#
#   postgres://user:password@host:port/postgres?sslmode=disable
#
# with a user that may create and drop databases. Without it a test cannot
# run, says so, and ends with status 3, as a test does for anything else it
# needs and does not have.
#
# pb_database makes a new, empty database and puts its address in
# PATCHBREECH_DATABASE, where every portal the test starts from then on
# finds it. Calling it again gives the next portal another one.
# pb_databases_drop removes every database the test made; it runs when the
# test ends, and a test with an ending of its own calls it there.
# pb_stored writes what the test's portal holds to a file, as a backup, for
# a test to look into: what used to be looked for in the portal's files.

pb_databases=""

pb_database() {
	if [ -z "${PATCHBREECH_TEST_DATABASE:-}" ]; then
		echo "CANNOT RUN: PATCHBREECH_TEST_DATABASE is not set. It names a PostgreSQL server this test may make a database on, as postgres://user:password@host:port/postgres?sslmode=disable"
		exit 3
	fi
	if ! PATCHBREECH_DATABASE=$("$PB" portal test-database create 2>&1); then
		echo "CANNOT RUN: no database could be made for this test on the server PATCHBREECH_TEST_DATABASE names: $PATCHBREECH_DATABASE"
		exit 3
	fi
	export PATCHBREECH_DATABASE
	pb_databases="$pb_databases $PATCHBREECH_DATABASE"
}

pb_databases_drop() {
	for pb_one in $pb_databases; do
		"$PB" portal test-database drop "$pb_one" >/dev/null 2>&1
	done
	pb_databases=""
}

pb_stored() { # file
	rm -f "$1"
	"$PB" portal backup "$1" >/dev/null
}

trap pb_databases_drop EXIT
# A test that is stopped from outside ends the way one that finishes does,
# so that what it started and the databases it made do not stay behind.
trap 'exit 143' INT TERM HUP
