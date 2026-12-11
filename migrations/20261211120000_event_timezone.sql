-- Add additive explicit IANA timezone column to events (independent of loc_timezone).
ALTER TABLE `events` ADD COLUMN `timezone` text NOT NULL DEFAULT '';
