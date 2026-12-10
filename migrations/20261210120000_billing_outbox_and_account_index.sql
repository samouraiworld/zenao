-- Add lookup index on payment_accounts(platform_type, platform_account_id) for
-- account.updated webhook lookups without breaking legacy duplicate detection.
-- Enforcing UNIQUE on this pair waits for the Lot 3B duplicate SQL check.
CREATE INDEX `idx_payment_accounts_platform_account` ON `payment_accounts` (`platform_type`, `platform_account_id`);

-- Create durable transactional email outbox for confirmed paid orders.
CREATE TABLE `order_email_outbox` (
  `order_id` text NOT NULL,
  `email_kind` text NOT NULL,
  `status` text NOT NULL DEFAULT 'pending',
  `attempts` integer NOT NULL DEFAULT 0,
  `next_attempt_at` integer NOT NULL,
  `lease_until` integer NOT NULL DEFAULT 0,
  `last_error` text NOT NULL DEFAULT '',
  `created_at` integer NOT NULL,
  `sent_at` integer NULL,
  PRIMARY KEY (`order_id`, `email_kind`),
  CONSTRAINT `fk_order_email_outbox_order` FOREIGN KEY (`order_id`) REFERENCES `orders` (`id`) ON UPDATE NO ACTION ON DELETE NO ACTION
);
-- Create index "idx_order_email_outbox_status_next_attempt" to table: "order_email_outbox"
CREATE INDEX `idx_order_email_outbox_status_next_attempt` ON `order_email_outbox` (`status`, `next_attempt_at`);
