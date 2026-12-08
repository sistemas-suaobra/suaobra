-- Lista Obras+: 1 passagem filtrada + total via window (sem 2ª query de count).
-- Dedup física fica no import (write-core), não em row_number runtime.
-- eff_end preferencialmente pré-calculado (stored_eff_end); fallback via {endDateExpr}.
with cop_norm as (
  select
    cop.id,
    cop.obra_number,
    cop.owner,
    cop.professional,
    cop.address,
    cop.bairro,
    cop.city,
    cop.state,
    cop.start_date,
    cop.end_date,
    cop.first_listing_date,
    cop.type,
    cop.activity,
    cop.size,
    cop.unidade,
    cop.has_owner_phone,
    cop.has_owner_email,
    cop.has_professional_phone,
    cop.has_professional_email,
    cop.eff_end as stored_eff_end,
    {artBlobExpr} as art_blob
  from core.core_obras_plus cop
  where cop.city = '{city}'
    and cop.size >= {sizeMin}
    and cop.size <= {sizeMax}
),
cop_base as (
  select
    id,
    obra_number,
    owner,
    professional,
    address,
    bairro,
    city,
    state,
    start_date,
    end_date,
    first_listing_date,
    type,
    activity,
    size,
    unidade,
    has_owner_phone,
    has_owner_email,
    has_professional_phone,
    has_professional_email,
    art_blob,
    {endDateExpr} as eff_end
  from cop_norm
),
filtered as (
  select
    cop.id as obra_id,
    cop.obra_number,
    cop.owner,
    cop.professional,
    cop.address,
    cop.bairro,
    cop.city,
    cop.state,
    cop.start_date,
    cop.eff_end as end_date,
    cop.first_listing_date,
    cop.type,
    cop.activity,
    cop.size,
    cop.unidade,
    cop.has_owner_phone,
    cop.has_owner_email,
    cop.has_professional_phone,
    cop.has_professional_email,
    l.visited_at,
    l.favorited_at,
    l.excluded_at,
    l.owner_contact_pending_at,
    l.professional_contact_pending_at,
    l.owner_contacted_at,
    l.professional_contacted_at,
    {hasNoteExpr} as has_note,
    {exportedAtExpr} as exported_at
  from cop_base cop
  left join main.lead l
    on cop.id = l.obra_id
    and l.team_id = '{teamId}'
  {noteJoin}
  {exportJoin}
  where 1=1
    and {statusCond}
    and {etapaCond}
    and {typeCond}
    and {neighborhoodCond}
    and {filterCond}
    and {dateFilterCond}
),
page as (
  select
    filtered.*,
    count(*) over() as total_count
  from filtered
  order by {order}
  limit {itemPerPage}
  offset {offset}
)
select
  page.*,
  exists (
    select 1 from main.campanha_destinatarios
    where team_id = '{teamId}'
      and obra_id = page.obra_id
      and contato_tipo = 'OWNER'
      and status not in ('FALHOU', 'IGNORADO')
  ) as owner_enviado_em,
  exists (
    select 1 from main.campanha_destinatarios
    where team_id = '{teamId}'
      and obra_id = page.obra_id
      and contato_tipo = 'PROFISSIONAL'
      and status not in ('FALHOU', 'IGNORADO')
  ) as professional_enviado_em
from page
order by {order}
