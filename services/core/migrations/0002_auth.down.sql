-- Revert P1.1 auth tables in reverse foreign-key order.

DROP TABLE IF EXISTS refresh_tokens;
DROP TABLE IF EXISTS email_login_codes;
DROP TABLE IF EXISTS auth_identities;
DROP TABLE IF EXISTS users;
