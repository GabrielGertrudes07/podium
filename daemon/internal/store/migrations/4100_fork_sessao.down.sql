-- 4100 down: some o vínculo do fork (as sessões forkadas continuam, só perdem a origem registrada).
ALTER TABLE session DROP COLUMN forked_from;
