#!/bin/sh
# Sign .rpm packages with a GnuPG key, each package itself, so that dnf can
# be told to check every package it installs and not only the index of the
# repository it came from:
#
#   sh tools/linux/sign-rpm.sh <signing key> <package> [package ...]
#
# tools/packages.sh runs this on the packages it builds when it is given a
# key; run by hand it signs packages that are built already. The signature
# is put in the package file, in place of any it had.
#
# The signing key is the ID of a GnuPG key whose secret part this account
# holds, looked for where GnuPG keeps this account's keys or in the folder
# GNUPGHOME names, which rpm follows as GnuPG does (rpmsign.8-4.19.md). No
# key is ever made here.
#
# Needs rpmsign, rpm's own tool for this (dnf install rpm-sign; on Debian
# and Ubuntu it comes with apt install rpm), and gpg, which rpmsign runs.
#
# A .deb is not signed this way and is not meant to be: Debian signs the
# index of a repository, which holds the checksum of every package, and
# not each package (SecureApt.html).
set -eu
KEY=${1:?usage: sign-rpm.sh <signing key> <package> [package ...]}
shift
[ $# -gt 0 ] || { echo "usage: sign-rpm.sh <signing key> <package> [package ...]"; exit 1; }
command -v rpmsign >/dev/null || { echo "CANNOT RUN: rpmsign is not installed, and a signing key was named (dnf install rpm-sign, or on Debian and Ubuntu apt install rpm)"; exit 3; }
command -v gpg >/dev/null || { echo "CANNOT RUN: gpg is not installed, and a signing key was named"; exit 3; }
gpg --batch --list-secret-keys "$KEY" >/dev/null 2>&1 || { echo "this account holds no secret GnuPG key named $KEY"; exit 1; }
LOG=$(mktemp)
trap 'rm -f "$LOG"' EXIT
# The key is named to rpm for this one run, as the macro its manual says
# to set, and nothing is written to this account's settings of rpm.
rpmsign --define "_gpg_name $KEY" --addsign "$@" >"$LOG" 2>&1 || { cat "$LOG"; exit 1; }
