# SPDX-License-Identifier: AGPL-3.0-only
# SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

# The image the acceptance suite runs beside Invidious': its database,
# divbast's PostgreSQL. Nothing builds this file. The suite reads the image
# from its FROM, and so does Renovate, which moves it as it moves the
# Containerfile's. CI's lint verifies it before the suite runs it.
FROM ghcr.io/divbast/postgres:19.0@sha256:2002668463f0d1a2c2e7398a2c5891fe235980875b959557911d4c8ca30e5737 AS postgres
