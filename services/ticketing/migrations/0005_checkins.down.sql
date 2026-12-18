-- Reverse migration 0005: drop check-in conflict audit log and QR public signing key metadata.
DROP TABLE IF EXISTS checkin_conflicts;
DROP TABLE IF EXISTS qr_signing_keys;
