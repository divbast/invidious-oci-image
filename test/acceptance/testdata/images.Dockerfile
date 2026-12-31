# SPDX-License-Identifier: AGPL-3.0-only
# SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

# The image the acceptance suite runs beside Invidious': its database,
# divbast's PostgreSQL. Nothing builds this file. The suite reads the image
# from its FROM, and so does Renovate, which moves it as it moves the
# Containerfile's. CI's lint verifies it before the suite runs it.
#
# The PostgreSQL image is not published yet, so this names the one that just
# build makes in divbast/postgres-oci-image, and CI cannot run the suite.
# Once it is published, name it here by tag and digest, as
# ghcr.io/divbast/postgres:<version>@sha256:<digest>. Nothing else changes.
FROM localhost/postgres:dev AS postgres
