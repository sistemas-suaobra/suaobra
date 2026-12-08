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
-- Mesma obra física nunca duplica (mesmo critério da listagem).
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
)
select count(1) cnt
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
