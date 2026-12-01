-- 1800 (plano 18): por que a sessão está parada (fim_do_turno, daemon_reiniciou, sem_confirmacao, limite_retomadas). Aditiva: vazio = não se sabe.
ALTER TABLE session ADD COLUMN stopped_reason TEXT NOT NULL DEFAULT '';
