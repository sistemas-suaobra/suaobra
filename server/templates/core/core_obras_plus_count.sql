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
)
select count(1) cnt
from cop_eff cop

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
