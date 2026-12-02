# Diablo release identification (shared by GNU Make and BSD Make).
# Override at build time: make VERS=6 SUBREV=REL-20261024
#
# Release identifiers after 6-CUR-20261024-BWH have no site suffix.
# When the next release is cut, SUBREV below is set to its identifier.
# A site that wants its own mark adds it at build time, for example
# make SUBREV=CUR-20261024-MYSITE
VERS ?= 6
SUBREV ?= CUR-20261024-BWH
