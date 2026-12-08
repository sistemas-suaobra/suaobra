-- Lembretes vencidos para aviso na plataforma (todas as telas).
-- alert_at é timestamp absoluto em ms. Usa ->> (texto) para aceitar
-- número ou string no JSON. Sem join em core.*: o sino não pode
-- depender do attach do core.db.
-- O aviso consome o lembrete (ack remove alert_at).
select
  lead.id as lead_id,
  coalesce(
    nullif(trim(nullif(lead.properties -> 'obra' ->> 'owner', 'null')), ''),
    'Lead'
  ) as owner,
  nullif(lead.properties -> 'obra' ->> 'city', 'null') as city,
  nullif(lead.properties -> 'obra' ->> 'state', 'null') as state,
  cast(lead.properties ->> 'alert_at' as integer) as alert_at
from main.lead
where lead.team_id = {:team_id}
  and {user_filter}
  and nullif(trim(coalesce(lead.properties ->> 'alert_at', '')), '') is not null
  and cast(lead.properties ->> 'alert_at' as integer) > 0
  and datetime(cast(lead.properties ->> 'alert_at' as integer) / 1000, 'unixepoch') <= datetime('now')
order by cast(lead.properties ->> 'alert_at' as integer) asc
limit 20
