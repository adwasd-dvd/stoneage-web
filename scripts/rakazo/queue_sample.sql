-- Use UTC. Pipe directly to queue_replay.py on the host; do not retain rows.
BEGIN READ ONLY;
WITH t AS (SELECT :'cutoff'::timestamp AS until),
sample AS (
    SELECT b.name AS seat,
           dense_rank() OVER (ORDER BY r."threadId") AS channel,
           r.trigger,
           extract(epoch FROM r."createdAt" - until) + 172800 AS arrival,
           extract(epoch FROM r."startedAt" - until) + 172800 AS started,
           extract(epoch FROM r."completedAt" - until) + 172800 AS ended,
           r.status,
           coalesce(ro."inChat" = false, false) AS detached,
           dense_rank() OVER (ORDER BY o.id) AS parent,
           o.id IS NOT NULL AS linked
      FROM runs r
      JOIN bots b ON b.id = r."botId"
      LEFT JOIN routines ro ON r."routineId" = ro.id
      LEFT JOIN messages m ON r."sourceMessageId" = m.id
      LEFT JOIN messages o ON o.id = m."replyToMessageId"
      CROSS JOIN t
     WHERE r."createdAt" >= until - interval '54 hours'
       AND r."createdAt" < until
       AND b."spaceId" = (SELECT id FROM spaces WHERE name = '石器时代工作室')
       AND r."spaceId" = b."spaceId"
       AND b.name IN ('PM','DEV-01','DEV-02','DEV-03','QA')
     ORDER BY r."createdAt", r.id
)
SELECT row_to_json(sample) FROM sample;
ROLLBACK;
