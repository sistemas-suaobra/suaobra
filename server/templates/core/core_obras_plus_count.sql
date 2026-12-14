-- Count leve (fallback). Preferir total_count da listagem.
-- Sem art_blob/prazo caros e sem dedup runtime.
-- cop.eff_end é a coluna pré-calculada (ou CAU se ainda null).
select count(1) cnt
from core.core_obras_plus cop

left join main.lead l
  on cop.id = l.obra_id
  and l.team_id = '{teamId}'

{noteJoin}
{exportJoin}

where cop.city = '{city}'
  and cop.size >= {sizeMin}
  and cop.size <= {sizeMax}
  and {statusCond}
  and {etapaCond}
  and {typeCond}
  and {neighborhoodCond}
  and {filterCond}
  and {dateFilterCond}
