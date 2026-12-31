-- SPDX-License-Identifier: AGPL-3.0-only
-- SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

-- Invidious' role, which is not a superuser, and its database. The password
-- is read from a file here, so that no log and no command line holds it.
DO $$ BEGIN
  EXECUTE format('CREATE ROLE invidious LOGIN PASSWORD %L',
    rtrim(pg_read_file('/run/secrets/invidious_password'), E'\r\n'));
END $$;
CREATE DATABASE invidious OWNER invidious;
