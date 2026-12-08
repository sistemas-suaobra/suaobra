with cop_norm as (
  select
    cop.*,
    {artBlobExpr} as art_blob
  from core.core_obras_plus cop
  where cop.city = '{city}'
    and cop.size >= {sizeMin}
    and cop.size <= {sizeMax}
),
cop_eff as (
  select
    cop_norm.*,
    {endDateExpr} as eff_end
  from cop_norm
),
-- Mesma obra física (owner+address+size+city+state) nunca duplica:
-- preferimos Projeto; senão o registro mais antigo.
cop_dedup as (
  select *
  from (
    select
      cop_eff.*,
      row_number() over (
        partition by
          lower(trim(coalesce(owner, ''))),
          lower(trim(coalesce(address, ''))),
          coalesce(size, 0),
          lower(trim(coalesce(city, ''))),
          lower(trim(coalesce(state, '')))
        order by
          case
            when instr(upper(coalesce(type, '')), 'PROJETO') > 0 then 0
            else 1
          end,
          coalesce(nullif(first_listing_date, ''), '9999-99-99'),
          coalesce(obra_number, '')
      ) as dedup_rn
    from cop_eff
  )
  where dedup_rn = 1
),
page as (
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
    n.id is not null as has_note,
    e.exported_at
  from cop_dedup cop
  left join main.lead l
    on cop.id = l.obra_id
    and l.team_id = '{teamId}'
  left join main.obra_note n
    on cop.id = n.obra_id
  left join main.obras_export_item e
    on cop.id = e.obra_id
    and e.team_id = '{teamId}'
  where 1=1
    and {statusCond}
    and {etapaCond}
    and {typeCond}
    and {neighborhoodCond}
    and {filterCond}
    and {dateFilterCond}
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
