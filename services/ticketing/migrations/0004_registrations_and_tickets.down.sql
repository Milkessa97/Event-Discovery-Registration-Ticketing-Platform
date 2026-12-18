-- Reverse migration 0004: drop tickets, registration_answers, and registrations in reverse FK order.
DROP TABLE IF EXISTS tickets;
DROP TABLE IF EXISTS registration_answers;
DROP TABLE IF EXISTS registrations;
