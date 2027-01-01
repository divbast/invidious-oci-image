# SPDX-License-Identifier: AGPL-3.0-only
# SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

# The image the acceptance suite runs beside Invidious': its database,
# divbast's PostgreSQL. Nothing builds this file. The suite reads the image
# from its FROM, and so does Renovate, which moves it as it moves the
# Containerfile's. CI's lint verifies it before the suite runs it.
FROM ghcr.io/divbast/postgres:19.0@sha256:0a273454c568e3ed40135f95ba9f9d9789fff606522f984ce2f80d9e0283cef0 AS postgres
