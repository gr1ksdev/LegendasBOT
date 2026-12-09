CREATE UNIQUE INDEX uq_payment_intents_external ON payment_intents (external_id) WHERE external_id IS NOT NULL;
