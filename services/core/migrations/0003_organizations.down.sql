-- Revert P1.2 organization tables in reverse foreign-key order.

DROP TABLE IF EXISTS organization_follows;
DROP TABLE IF EXISTS organization_invitations;
DROP TABLE IF EXISTS organization_members;
DROP TABLE IF EXISTS organizations;
