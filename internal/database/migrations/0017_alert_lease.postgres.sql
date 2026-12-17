-- 0017 (Postgres): lease do claim de alerta em coluna própria.
--
-- Antes a reserva em andamento morava em last_sent_at (valor no
-- futuro): crash entre reserva e envio perdia o resumo do dia,
-- porque a próxima rodada via last_sent_at > notBefore para
-- sempre naquela chave. lease_until separado permite reivindicar
-- lease expirado sem confundir com envio confirmado.
ALTER TABLE admin_alert_states ADD COLUMN IF NOT EXISTS lease_until timestamptz;
