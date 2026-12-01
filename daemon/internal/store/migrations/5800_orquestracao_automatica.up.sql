-- 5800 (plano 58): orquestração automática. session.orchestrator_reason = motivo que a própria sessão deu ao chamar
-- tornar_orquestradora ('' = não foi a sessão que se marcou: não é orquestradora, ou o dono marcou). Aditiva.
ALTER TABLE session ADD COLUMN orchestrator_reason TEXT NOT NULL DEFAULT '';
