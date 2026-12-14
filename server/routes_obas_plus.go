
package server

import (
	"bytes"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/flarco/dbio/filesys"
	"github.com/flarco/dbio/iop"
	"github.com/flarco/g"
	"github.com/labstack/echo/v5"
	"github.com/pocketbase/dbx"
	"github.com/samber/lo"
	"github.com/spf13/cast"
	"github.com/suaobra/suaobra-app/store"
	"golang.org/x/exp/slices"
)

// QueryLeadsPlus retorna todos os possíveis leads igual a tela de Obras-Plus
func QueryLeadsPlus(c echo.Context) error {
	// Reutiliza a lógica de QueryObrasPlus
	return QueryObrasPlus(c)
}

type RecordObrasPlus struct {
	Owner        string `json:"owner"`
	Professional string `json:"professional"`
	Address      string `json:"address"`
	Size         int    `json:"size"`
	ObraNumber   int    `json:"obra_number"`
	PhoneNumbers string `json:"phone_numbers"`
	Type         string `json:"type"`
	StartDate    string `json:"start_date"`
	EndDate      string `json:"end_date"`
}

func validateCity(city string) bool {
	city = strings.TrimSpace(city)
	if city == "" || !validateFilter(city) {
		return false
	}

	store.EnsureCoreReady()
	_, ok := store.ObrasCities[city]
	return ok
}

func validateFilter(filter string) bool {
	filter = strings.ToLower(filter)
	switch {
	case strings.Contains(filter, "'"):
		return false
	}
	return true
}

func makeTypeCond(tipo string) string {
	tipo = strings.TrimSpace(tipo)
	switch strings.ToLower(tipo) {
	case "", "todos":
		return "1=1"
	case "outros", "6 - OUTRAS", "6 - OUTROS":
		// Qualquer tipo que não caia nas faixas 1–5 (inclui "6 - …" e textos soltos).
		return `(
			upper(trim(cop.type)) not like '1 - %'
			and upper(trim(cop.type)) not like '2 - %'
			and upper(trim(cop.type)) not like '3 - %'
			and upper(trim(cop.type)) not like '4 - %'
			and upper(trim(cop.type)) not like '5 - %'
			and upper(trim(cop.type)) not like '%PROJETO%'
			and upper(trim(cop.type)) not like '%EXECUCAO%'
			and upper(trim(cop.type)) not like '%EXECUÇÃO%'
			and upper(trim(cop.type)) not like '%GESTAO%'
			and upper(trim(cop.type)) not like '%GESTÃO%'
			and upper(trim(cop.type)) not like '%MEIO AMBIENTE%'
			and upper(trim(cop.type)) not like '%ATIVIDADES ESPECIAIS%'
		)`
	}

	blob := "upper(trim(cop.type))"
	groups := map[string][]string{
		"1 - PROJETO": {
			blob + " like '1 - %'",
			blob + " like '%PROJETO%'",
		},
		"2 - EXECUCAO": {
			blob + " like '2 - %'",
			blob + " like '%EXECUCAO%'",
			blob + " like '%EXECUÇÃO%'",
		},
		"3 - GESTAO": {
			blob + " like '3 - %'",
			blob + " like '%GESTAO%'",
			blob + " like '%GESTÃO%'",
		},
		"4 - MEIO AMBIENTE E PLANEJAMENTO REGIONAL E URBANO": {
			blob + " like '4 - %'",
			blob + " like '%MEIO AMBIENTE%'",
			blob + " like '%PLANEJAMENTO REGIONAL%'",
			blob + " like '%PLANEJAMENTO URBANO%'",
		},
		"5 - ATIVIDADES ESPECIAIS EM ARQUITETURA E URBANISMO": {
			blob + " like '5 - %'",
			blob + " like '%ATIVIDADES ESPECIAIS%'",
		},
	}

	upper := strings.ToUpper(tipo)
	parts, ok := groups[upper]
	if !ok {
		return "1=1"
	}
	return "(" + strings.Join(parts, " or ") + ")"
}

func makeFilterCond(filter string) string {
	if filter == "" {
		return "1=1"
	}

	whereArr := []string{
		g.F("owner like '%s'", "%"+filter+"%"),
		g.F("professional like '%s'", "%"+filter+"%"),
		g.F("address like '%s'", "%"+filter+"%"),
		g.F("type like '%s'", "%"+filter+"%"),
	}
	return "(" + strings.Join(whereArr, " or ") + ")"
}

func makeNeighborhoodCond(neighborhoods []string) string {
	if len(neighborhoods) == 0 || (len(neighborhoods) == 1 && neighborhoods[0] == "") {
		return "1=1"
	}

	whereArr := lo.Map(neighborhoods, func(n string, i int) string {
		return g.F("cop.bairro = '%s'", n)
	})
	return "(" + strings.Join(whereArr, " or ") + ")"
}

func makeStatusCond(statuses []string) string {
	const (
		StatusAndamento               string = "em-andamento"
		StatusComTelefone             string = "com-telefone"
		StatusComTelefoneProprietario string = "com-telefone-proprietario"
		StatusComTelefoneProfissional string = "com-telefone-profissional"
		StatusComEmail                string = "com-email"
		StatusContactado              string = "contactado"
		StatusNaoContactado           string = "nao-contactado"
		StatusContactoPendente        string = "contato-pendente"
		StatusComObservacao           string = "com-observacao"
		StatusVisitada                string = "ja-visitada"
		StatusNaoVisitada             string = "nao-visitada"
		StatusExportada               string = "ja-exportada"
		StatusNaoExportada            string = "nao-exportada"
		StatusFavorita                string = "favorita"
		StatusExcluida                string = "excluida"
	)

	whereArr := []string{}

	if slices.Contains(statuses, StatusAndamento) {
		// Execução já iniciada e ainda não finalizada (date() ignora horário).
		// Usa eff_end (prazo tipo × metragem), não o end_date cru do CAU.
		whereArr = append(whereArr, fmt.Sprintf(`(
			(cop.type like '%%EXECUCAO%%' or cop.type like '%%EXECUÇÃO%%')
			and date(cop.start_date) <= date('now')
			and date(%s) >= date('now')
		)`, effEndCol))
	}

	if slices.Contains(statuses, StatusComTelefone) {
		whereArr = append(whereArr, "( nullif(cop.has_owner_phone, '') or nullif(cop.has_professional_phone, '') )")
	}

	if slices.Contains(statuses, StatusComTelefoneProprietario) {
		whereArr = append(whereArr, "( nullif(cop.has_owner_phone, '') )")
	}

	if slices.Contains(statuses, StatusComTelefoneProfissional) {
		whereArr = append(whereArr, "( nullif(cop.has_professional_phone, '') )")
	}

	if slices.Contains(statuses, StatusComEmail) {
		whereArr = append(whereArr, "( nullif(cop.has_owner_email, '') or nullif(cop.has_professional_email, '') )")
	}

	// Usa colunas do LEFT JOIN em main.lead (alias l) — evita IN/NOT IN que
	// materializam a tabela lead do time a cada request (full scan / anti-join caro).
	if slices.Contains(statuses, StatusVisitada) {
		whereArr = append(whereArr, "( l.visited_at > '' )")
	}

	if slices.Contains(statuses, StatusNaoVisitada) {
		whereArr = append(whereArr, "( coalesce(l.visited_at, '') = '' )")
	}

	if slices.Contains(statuses, StatusExportada) {
		whereArr = append(whereArr, "( e.exported_at > '' )")
	}

	if slices.Contains(statuses, StatusNaoExportada) {
		whereArr = append(whereArr, "( coalesce(e.exported_at, '') = '' )")
	}

	if slices.Contains(statuses, StatusContactado) {
		whereArr = append(whereArr, "( l.owner_contacted_at > '' or l.owner_contact_pending_at > '' or l.professional_contacted_at > '' or l.professional_contact_pending_at > '' )")
	}

	if slices.Contains(statuses, StatusNaoContactado) {
		whereArr = append(whereArr, "( coalesce(l.owner_contact_pending_at, '') = '' and coalesce(l.professional_contact_pending_at, '') = '' )")
	}

	if slices.Contains(statuses, StatusContactoPendente) {
		whereArr = append(whereArr, "( (l.owner_contact_pending_at > '' and coalesce(l.owner_contacted_at, '') = '') or (l.professional_contact_pending_at > '' and coalesce(l.professional_contacted_at, '') = '') )")
	}

	if slices.Contains(statuses, StatusFavorita) {
		whereArr = append(whereArr, "( l.favorited_at > '' )")
	}

	if slices.Contains(statuses, StatusComObservacao) {
		whereArr = append(whereArr, "( n.id is not null )")
	}

	if slices.Contains(statuses, StatusExcluida) {
		whereArr = append(whereArr, "( l.excluded_at > '' )")
	} else {
		// exclude by default
		whereArr = append(whereArr, "( coalesce(l.excluded_at, '') = '' )")
	}

	if len(whereArr) == 0 {
		return "1=1"
	}
	return "(" + strings.Join(whereArr, " and ") + ")"
}

// artBlobSQL normaliza type + activity para comparar o tipo ART sem acento.
func artBlobSQL() string {
	expr := "upper(trim(coalesce(cop.type, '') || ' ' || coalesce(cop.activity, '')))"
	for _, pair := range [][2]string{
		{"Á", "A"}, {"À", "A"}, {"Â", "A"}, {"Ã", "A"},
		{"É", "E"}, {"Ê", "E"},
		{"Í", "I"},
		{"Ó", "O"}, {"Ô", "O"}, {"Õ", "O"},
		{"Ú", "U"},
		{"Ç", "C"},
	} {
		expr = fmt.Sprintf("replace(%s, '%s', '%s')", expr, pair[0], pair[1])
	}
	return expr
}

// prazoMesesSQL devolve os meses da tabela tipo ART × metragem
// (mesmo padrão de site-suaobra/lib/obras/etapa.ts).
// Usa a coluna/alias art_blob (normalizado uma vez no CTE) — nunca inline
// artBlobSQL() aqui, senão o parser do SQLite estoura (parser stack overflow).
// Faixas: ≤250 → coluna pequena; ≤500 → média; >500 → grande (500–1000
// entra na faixa grande para não subestimar).
func prazoMesesSQL() string {
	const blob = "art_blob"
	has := func(s string) string {
		return fmt.Sprintf("instr(%s, '%s') > 0", blob, s)
	}
	execucaoBySize := `case
		when coalesce(size, 0) <= 250 then 12
		when coalesce(size, 0) <= 500 then 18
		else 28
	end`
	projetoBySize := `case
		when coalesce(size, 0) <= 250 then 6
		when coalesce(size, 0) <= 500 then 10
		else 18
	end`

	return fmt.Sprintf(`case
		when %s then 3
		when %s then 10
		when %s then (%s)
		when %s then 10
		when %s or %s or %s then 1
		when %s and %s then 2
		when %s and %s then 12
		when %s or %s then (%s)
		else (%s)
	end`,
		has("AVALIACAO"),
		has("INTERIOR"),
		has("ACOMPANHAMENTO"), execucaoBySize,
		has("REFORMA"),
		has("VENTIL"), has("EXAUST"), has("CLIMATIZ"),
		has("ESTRUTURA METAL"), has("PROJETO"),
		has("ESTRUTURA METAL"), has("EXECU"),
		has("PROJETO ARQUITETONICO"), has("PROJETO DE ARQUITETURA"), projetoBySize,
		execucaoBySize,
	)
}

// effectiveEndDateSQL recalcula o término a partir do início + prazo
// tipo ART × metragem. Se não houver start_date, mantém o end_date do CAU.
// Colunas sem prefixo: pensadas para o CTE cop_norm (size, start_date, end_date, art_blob).
func effectiveEndDateSQL() string {
	return fmt.Sprintf(`(
		case
			when trim(coalesce(start_date, '')) != ''
			then date(start_date, '+' || (%s) || ' months')
			else end_date
		end
	)`, prazoMesesSQL())
}

// effEndCol: alias já resolvido no CTE cop_base (lista) ou coluna da tabela (count).
// Nunca embutir artBlob/prazoMeses aqui — o parser do SQLite estoura.
const effEndCol = "cop.eff_end"

func needsEffectiveEnd(etapas, statuses []string, endDateFrom, endDateTo string) bool {
	if endDateFrom != "" || endDateTo != "" {
		return true
	}
	if slices.Contains(statuses, "em-andamento") {
		return true
	}
	for _, etapa := range etapas {
		switch strings.ToLower(strings.TrimSpace(etapa)) {
		case "", "todos":
			continue
		default:
			return true
		}
	}
	return false
}

func obraEtapaExprs() (notProjeto, hasDates, pct string) {
	end := effEndCol
	notProjeto = `(upper(trim(cop.type)) not like '1 - PROJETO%' and upper(trim(cop.type)) not like '%PROJETO%')`
	hasDates = fmt.Sprintf(`(cop.start_date > '' and %s > '' and julianday(%s) > julianday(cop.start_date))`, end, end)
	pct = fmt.Sprintf(`(cast(julianday('now') - julianday(cop.start_date) as real) / nullif(cast(julianday(%s) - julianday(cop.start_date) as real), 0))`, end)
	return
}

func makeEtapaCond(etapas []string) string {
	if len(etapas) == 0 || slices.Contains(etapas, "todos") {
		return "1=1"
	}

	notProjeto, hasDates, pct := obraEtapaExprs()
	end := effEndCol
	inPeriod := fmt.Sprintf(`(date('now') >= date(cop.start_date) and date('now') <= date(%s))`, end)

	conds := []string{}
	for _, etapa := range etapas {
		switch strings.ToLower(strings.TrimSpace(etapa)) {
		case "planejamento":
			conds = append(conds, g.F(`(%s and %s and date('now') < date(cop.start_date))`, notProjeto, hasDates))
		case "inicio":
			conds = append(conds, g.F(`(%s and %s and (date('now') < date(cop.start_date) or (%s and %s <= 0.33)))`, notProjeto, hasDates, inPeriod, pct))
		case "estrutura":
			conds = append(conds, g.F(`(%s and %s and %s and %s > 0.33 and %s <= 0.66)`, notProjeto, hasDates, inPeriod, pct, pct))
		case "acabamento":
			conds = append(conds, g.F(`(%s and %s and %s and %s > 0.66)`, notProjeto, hasDates, inPeriod, pct))
		case "finalizada":
			conds = append(conds, g.F(`(%s and %s and date('now') > date(%s))`, notProjeto, hasDates, end))
		}
	}

	if len(conds) == 0 {
		return "1=1"
	}
	return "(" + strings.Join(conds, " or ") + ")"
}

// makeOrderSQL traduz o código de ordenação do frontend em SQL estável.
// obra_number desempatam o mesmo dia de listagem (RRT maior = mais novo).
func makeOrderSQL(order string) (string, bool) {
	switch order {
	case "first_listing_date-desc,start_date-desc":
		return "first_listing_date DESC, start_date DESC, obra_number DESC", true
	case "first_listing_date-asc,start_date-asc":
		return "first_listing_date ASC, start_date ASC, obra_number ASC", true
	case "size-desc":
		return "size DESC, obra_number DESC", true
	case "size-asc":
		return "size ASC, obra_number ASC", true
	default:
		return "", false
	}
}

func makeDateFilterCond(startDateFrom, startDateTo, endDateFrom, endDateTo string) string {
	whereArr := []string{}

	// Validação básica de formato de data (YYYY-MM-DD)
	validateDate := func(dateStr string) bool {
		if dateStr == "" {
			return true
		}
		// Verificação simples do formato YYYY-MM-DD
		if len(dateStr) == 10 && dateStr[4] == '-' && dateStr[7] == '-' {
			return true
		}
		return false
	}

	if !validateDate(startDateFrom) || !validateDate(startDateTo) || 
	   !validateDate(endDateFrom) || !validateDate(endDateTo) {
		return "1=1" // Se alguma data for inválida, ignora os filtros
	}

	// Filtros de data de início
	if startDateFrom != "" {
		whereArr = append(whereArr, g.F("cop.start_date >= '%s'", startDateFrom))
	}
	if startDateTo != "" {
		whereArr = append(whereArr, g.F("cop.start_date <= '%s'", startDateTo))
	}

	// Filtros de data de fim (eff_end = início + prazo tipo × metragem)
	if endDateFrom != "" {
		whereArr = append(whereArr, fmt.Sprintf("%s >= '%s'", effEndCol, endDateFrom))
	}
	if endDateTo != "" {
		whereArr = append(whereArr, fmt.Sprintf("%s <= '%s'", effEndCol, endDateTo))
	}

	if len(whereArr) == 0 {
		return "1=1"
	}
	
	return "(" + strings.Join(whereArr, " and ") + ")"
}

func QueryCities(c echo.Context) error {
	cities := lo.Keys(store.ObrasCities)
	sort.Strings(cities)
	return c.JSON(200, cities)
}

func QueryObrasPlusContacts(c echo.Context) error {
	req := NewRequest(c)
	nome := c.QueryParam("nome")
	uf := c.QueryParam("uf")
	cidade := c.QueryParam("cidade")

	for _, val := range []string{nome, uf, cidade} {
		if !validateFilter(val) {
			return ErrJSON(404, g.Error("invalid filter"))
		}
	}

	m := g.M(
		"nome", nome,
		"uf", uf,
		"cidade", cidade,
	)
	coreObrasPlusPhoneSQL, _ := templates.ReadFile("templates/core/core_obras_plus_phone.sql")
	dataPhone, err := req.SqlQuery(g.Rm(string(coreObrasPlusPhoneSQL), m))
	if err != nil {
		return ErrJSON(502, err, "error querying phone data")
	}

	coreObrasPlusEmailSQL, _ := templates.ReadFile("templates/core/core_obras_plus_email.sql")
	dataEmail, err := req.SqlQuery(g.Rm(string(coreObrasPlusEmailSQL), m))
	if err != nil {
		return ErrJSON(502, err, "error querying email data")
	}

	records := dataPhone.RecordsCasted(true)
	filtered := make([]map[string]any, 0, len(records))
	for _, rec := range records {
		tel := cast.ToString(rec["telephone"])
		if tel == "" {
			tel = cast.ToString(rec["telefone"])
		}
		if phoneDDDMatchesUF(tel, uf) {
			filtered = append(filtered, rec)
		}
	}
	records = filtered
	records = append(records, dataEmail.RecordsCasted(true)...)

	return c.JSON(200, g.M("records", records))

}

func QueryCityNeighborhood(c echo.Context) (err error) {
	req := NewRequest(c)

	city := c.QueryParam("city")
	if found := validateCity(city); !found {
		return ErrJSON(404, g.Error("invalid city %s", city))
	}

	coreObrasPlusNeighborhood, _ := templates.ReadFile("templates/core/core_obras_plus_neighborhood.sql")

	data, err := req.SqlQuery(g.Rm(string(coreObrasPlusNeighborhood), g.M("city", city)))
	if err != nil {
		return ErrJSON(502, err, "error querying data")
	}

	return c.JSON(200, g.M("barrios", data.ColValuesStr(0)))
}

func QueryObrasPlus(c echo.Context) (err error) {
	req := NewRequest(c)

	city := c.QueryParam("city")
	neighborhoods := strings.Split(c.QueryParam("bairro"), "|")
	order := c.QueryParam("order")
	statuses := strings.Split(c.QueryParam("statuses"), ",")
	etapas := strings.Split(c.QueryParam("etapas"), ",")
	tipo := c.QueryParam("type")
	export := cast.ToBool(c.QueryParam("export"))
	filter := strings.TrimSpace(c.QueryParam("filter"))
	offset := cast.ToInt(c.QueryParam("offset"))
	sizeMin := cast.ToInt(c.QueryParam("sizeMin"))
	sizeMax := cast.ToInt(c.QueryParam("sizeMax"))
	itemPerPage := cast.ToInt(c.QueryParam("itemsPerPage"))
	startDateFrom := strings.TrimSpace(c.QueryParam("startDateFrom"))
	startDateTo := strings.TrimSpace(c.QueryParam("startDateTo"))
	endDateFrom := strings.TrimSpace(c.QueryParam("endDateFrom"))
	endDateTo := strings.TrimSpace(c.QueryParam("endDateTo"))

	user, err := getUser(c, req.UserID())
	if err != nil {
		return ErrJSON(404, g.Error("invalid user id"))
	}

	if sizeMax == 0 {
		sizeMax = 9999999
	}

	if user.ID != "" && user.Team.Export > 0 {
		if itemPerPage == 0 || itemPerPage > user.Team.Export {
			itemPerPage = user.Team.Export
		}
	} else if itemPerPage > 50 {
		itemPerPage = 50
	} else if itemPerPage <= 0 {
		itemPerPage = 10
	}

	orderSQL, ok := makeOrderSQL(order)
	if found := validateCity(city); !found {
		return ErrJSON(404, g.Error("invalid city %s", city))
	} else if !ok {
		return ErrJSON(404, g.Error("invalid order"))
	} else if !validateFilter(filter) {
		return ErrJSON(404, g.Error("invalid filter"))
	}

	coreObrasPlusSQL, _ := templates.ReadFile("templates/core/core_obras_plus.sql")
	coreObrasPlusEnrichedSQL, _ := templates.ReadFile("templates/core/core_obras_plus_enriched.sql")

	sql := string(coreObrasPlusSQL)

	if export {
		sql = g.Rm(
			string(coreObrasPlusEnrichedSQL),
			g.M("coreObrasPlusSQL", string(coreObrasPlusSQL)),
		)
		offset = 0

		if user.Team.ID != "" {
			allowed, err := capObrasExportRows(user.Team.ID, itemPerPage, time.Now())
			if err != nil {
				return ErrJSON(500, err, "erro ao verificar limite de exportação")
			}
			if allowed <= 0 {
				return ErrJSON(429, g.Error("limite diário de exportação atingido (máximo %d leads por dia)", maxObrasExportLeadsPerDay))
			}
			itemPerPage = allowed
		}
	}

	// Sempre coluna pré-calculada / CAU. Recalcular prazo no SQL da lista
	// (artBlob + replace + prazoMeses) estoura o parser do SQLite.
	artBlobExpr := "''"
	endDateExpr := "coalesce(nullif(trim(stored_eff_end), ''), end_date)"

	needNote := slices.Contains(statuses, "com-observacao")
	needExport := slices.Contains(statuses, "ja-exportada") || slices.Contains(statuses, "nao-exportada")
	noteJoin := ""
	hasNoteExpr := "0"
	if needNote {
		noteJoin = "left join main.obra_note n on cop.id = n.obra_id"
		hasNoteExpr = "n.id is not null"
	}
	exportJoin := ""
	exportedAtExpr := "cast(null as text)"
	if needExport {
		exportJoin = "left join main.obras_export_item e on cop.id = e.obra_id and e.team_id = '{teamId}'"
		exportedAtExpr = "e.exported_at"
	}

	m := g.M(
		"city", city,
		"order", orderSQL,
		"sizeMin", sizeMin,
		"sizeMax", sizeMax,
		"neighborhoodCond", makeNeighborhoodCond(neighborhoods),
		"statusCond", makeStatusCond(statuses),
		"etapaCond", makeEtapaCond(etapas),
		"typeCond", makeTypeCond(tipo),
		"filterCond", makeFilterCond(filter),
		"dateFilterCond", makeDateFilterCond(startDateFrom, startDateTo, endDateFrom, endDateTo),
		"artBlobExpr", artBlobExpr,
		"endDateExpr", endDateExpr,
		"noteJoin", noteJoin,
		"exportJoin", g.Rm(exportJoin, g.M("teamId", user.Team.ID)),
		"hasNoteExpr", hasNoteExpr,
		"exportedAtExpr", exportedAtExpr,
		"itemPerPage", itemPerPage,
		"offset", offset,
		"teamId", user.Team.ID,
	)

	data, err := req.SqlQuery(g.Rm(sql, m))
	if err != nil {
		return ErrJSON(502, err, "error querying data")
	}

	if export {
		c.Set("data", data)
		return nil
	}

	records := data.RecordsCasted(true)

	total := 0
	if len(records) > 0 {
		total = cast.ToInt(records[0]["total_count"])
	} else if offset > 0 {
		// Página além do fim: total via count leve (sem 2ª passagem pesada de prazo/dedup).
		sqlCount, _ := templates.ReadFile("templates/core/core_obras_plus_count.sql")
		countData, countErr := req.SqlQuery(g.Rm(string(sqlCount), m))
		if countErr == nil && len(countData.Rows) > 0 {
			total = cast.ToInt(countData.Rows[0][0])
		}
	}

	// cast bool + remove coluna interna
	for i, rec := range records {
		records[i]["has_owner_phone"] = cast.ToBool(rec["has_owner_phone"])
		records[i]["has_owner_email"] = cast.ToBool(rec["has_owner_email"])
		records[i]["has_professional_phone"] = cast.ToBool(rec["has_professional_phone"])
		records[i]["has_professional_email"] = cast.ToBool(rec["has_professional_email"])
		delete(records[i], "total_count")
	}

	return c.JSON(200, g.M("records", records, "total", total))
}

func QueryObrasPlusExport(c echo.Context) error {
	city := c.QueryParam("city")

	if city == "" {
		return ErrJSON(404, g.Error("did not provide city"))
	}

	err := QueryObrasPlus(c)
	if err != nil {
		return err
	}

	data := c.Get("data").(iop.Dataset)

	// sometimes returns 0 rows due to sqlite?
	// check length of rows, delay and try again
	if len(data.Rows) == 0 {
		time.Sleep(2 * time.Second)
		err := QueryObrasPlus(c)
		if err != nil {
			return err
		}
		data = c.Get("data").(iop.Dataset)
	}

	req := NewRequest(c)
	if user, err := getUser(c, req.UserID()); err == nil {
		now := time.Now()
		if err := recordObrasExport(user.Team.ID, user.ID, len(data.Rows), now); err != nil {
			g.Warn("falha ao registrar exportação obras+: %v", err)
		}

		obraIDs := make([]string, 0, len(data.Rows))
		obraIDIdx := -1
		for i, col := range data.Columns {
			if strings.EqualFold(col.Name, "obra_id") {
				obraIDIdx = i
				break
			}
		}
		if obraIDIdx >= 0 {
			for _, row := range data.Rows {
				if obraIDIdx < len(row) {
					if id := strings.TrimSpace(cast.ToString(row[obraIDIdx])); id != "" {
						obraIDs = append(obraIDs, id)
					}
				}
			}
		}
		if err := recordObrasExportItems(user.Team.ID, user.ID, obraIDs, now); err != nil {
			g.Warn("falha ao registrar obras exportadas: %v", err)
		}

		exportedCount := len(data.Rows)
		app := req.App
		teamID := user.Team.ID
		teamName := user.Team.Name
		exporterEmail := user.Email
		go func() {
			maybeAlertExportDailyLimit(app, teamID, teamName, exporterEmail, exportedCount, now)
		}()
	}

	// translate columns
	sCols := []string{"address", "bairro", "city", "state", "size", "owner", "professional", "start_date", "end_date", "owner_first_email", "professional_first_email", "owner_first_telefone", "professional_first_telefone", "owner_emails", "professional_emails", "owner_telefones", "professional_telefones"}
	tCols := []string{"ENDERCO", "BAIRRO", "CIDADE", "UF", "TAMANHO", "PROPRIETARIO", "PROFISSIONAL", "DATA_DE_INICIO", "PREVISAO_DE_TERMINO", "PROPRIETARIO_EMAIL", "PROFISSIONAL_EMAIL", "PROPRIETARIO_TELEFONE", "PROFISSIONAL_TELEFONE", "PROPRIETARIO_EMAILS_OUTROS", "PROFISSIONAL_EMAILS_OUTROS", "PROPRIETARIO_TELEFONES_OUTROS", "PROFISSIONAL_TELEFONES_OUTROS"}

	newData := iop.NewDataset(iop.NewColumnsFromFields(tCols...))
	fm := data.Columns.FieldMap(true)
	for _, row := range data.Rows {
		nRow := make([]any, len(tCols))
		for i, col := range sCols {
			nRow[i] = row[fm[col]]
		}
		newData.Rows = append(newData.Rows, nRow)
	}

	xls := filesys.NewExcel()
	err = xls.WriteSheet("Sheet1", newData.Stream(), "overwrite")
	if err != nil {
		return ErrJSON(502, err, "error writing excel")
	}

	buf := new(bytes.Buffer)
	err = xls.WriteToWriter(buf)
	if err != nil {
		return ErrJSON(502, err, "error writing excel buffer")
	}

	return c.Blob(http.StatusOK, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", buf.Bytes())
}

func PatchLeadToggle(c echo.Context) error {
	c.Set("team_id", c.QueryParam("team_id"))

	req := NewRequest(c)

	if err := req.ValidatePayload("team_id", "obra_id", "toggle_col"); err != nil {
		return ErrJSON(404, err)
	}

	data, err := LeadToggle(&req)
	if err != nil {
		return err
	}
	return c.JSON(200, data)
}

func LeadToggle(req *Request) (data map[string]any, err error) {

	where := dbx.NewExp(
		"team_id = {:team_id} and obra_id = {:obra_id}",
		req.Payload.Map(),
	)
	records, err := req.Dao().FindRecordsByExpr("lead", where)
	if err != nil {
		return nil, ErrJSON(500, err, "error querying lead")
	}

	if len(records) == 0 {
		// need to insert into lead, fills the record pointer
		err := req.CreateRecord("lead")
		if err != nil {
			return nil, ErrJSON(500, err, "error creating record")
		}

		// set owner_id to user who created record
		req.Record.Set("owner_id", req.UserID())
	} else {
		req.Record = records[0]
	}

	// toggle
	toggleCol := req.Payload.String("toggle_col")
	toggleVal := req.Record.GetDateTime(toggleCol)
	if toggleVal.IsZero() || toggleVal.String() == "" {
		req.Record.Set(toggleCol, time.Now().UTC())
	} else if !g.In(toggleCol, "owner_contact_pending_at", "professional_contact_pending_at", "owner_contacted_at", "professional_contacted_at") {
		req.Record.Set(toggleCol, nil)
	}

	g.Debug("set toggleCol (%s) for %s to %s", toggleCol, req.Record.Get("id"), req.Record.GetDateTime(toggleCol).String())

	if err = req.SaveRecord(); err != nil {
		return nil, ErrJSON(500, err, "error saving record")
	}

	// Quando favorita, enriquece com dados de contato do core.db
	if !req.Record.GetDateTime("favorited_at").IsZero() {
		enriquecerLeadComContato(req)
		
		if err = addLeadToVendaMaisList(req); err != nil {
			return nil, ErrJSON(500, err, "error adding lead to list")
		}
	}

	data = g.M(
		"lead_id", req.Record.Get("id"),
		"list_lead_id", req.Payload["list_lead_id"],
		"visited_at", req.Record.GetDateTime("visited_at").String(),
		"favorited_at", req.Record.GetDateTime("favorited_at").String(),
		"excluded_at", req.Record.GetDateTime("excluded_at").String(),
		"owner_contacted_at", req.Record.GetDateTime("owner_contacted_at").String(),
		"professional_contacted_at", req.Record.GetDateTime("professional_contacted_at").String(),
	)
	return data, nil
}

// enriquecerLeadComContato busca dados de contato do core.db e salva em properties do lead
// no formato que o Venda Mais lê: properties.contacts[] + properties.obra.telefone.
func enriquecerLeadComContato(req *Request) {
	obraID := req.Record.GetString("obra_id")
	if obraID == "" {
		return
	}

	sqlObra := `
		SELECT
			owner,
			professional,
			address,
			bairro,
			city,
			state,
			size,
			start_date,
			end_date
		FROM core.core_obras_plus
		WHERE id = {:obraID}
		LIMIT 1
	`

	boundSQL := store.BindSQL(sqlObra, map[string]any{"obraID": obraID})
	dataObra, err := store.MainDB.Query(boundSQL)
	if err != nil {
		g.Warn("Erro ao buscar obra %s: %v", obraID, err)
		return
	}

	recsObra := dataObra.RecordsCasted(true)
	if len(recsObra) == 0 {
		return
	}

	obra := recsObra[0]
	owner := strings.TrimSpace(cast.ToString(obra["owner"]))
	professional := strings.TrimSpace(cast.ToString(obra["professional"]))
	cidade := cast.ToString(obra["city"])
	uf := cast.ToString(obra["state"])
	locLabel := strings.TrimSpace(strings.Join([]string{cidade, uf}, ", "))

	if owner == "" && professional == "" {
		return
	}

	ownerTel := ""
	ownerEmail := ""
	if owner != "" {
		ownerTel = buscarTelefoneParaLead(owner, cidade, uf)
		ownerEmail = buscarEmailParaLead(owner, cidade, uf)
	}

	profTel := ""
	profEmail := ""
	if professional != "" {
		profTel = buscarTelefoneParaLead(professional, cidade, uf)
		profEmail = buscarEmailParaLead(professional, cidade, uf)
	}

	contacts := make([]map[string]any, 0, 2)
	if owner != "" && (ownerTel != "" || ownerEmail != "") {
		contacts = append(contacts, g.M(
			"contact_id", "owner",
			"name", owner,
			"telephone", ownerTel,
			"email", ownerEmail,
			"city", locLabel,
			"state", uf,
		))
	}
	if professional != "" && (profTel != "" || profEmail != "") {
		contacts = append(contacts, g.M(
			"contact_id", "professional",
			"name", professional,
			"telephone", profTel,
			"email", profEmail,
			"city", locLabel,
			"state", uf,
		))
	}

	telefonePrincipal := ownerTel
	if telefonePrincipal == "" {
		telefonePrincipal = profTel
	}
	emailPrincipal := ownerEmail
	if emailPrincipal == "" {
		emailPrincipal = profEmail
	}
	nomePrincipal := owner
	if telefonePrincipal == profTel && ownerTel == "" && professional != "" {
		nomePrincipal = professional
	}
	if nomePrincipal == "" {
		nomePrincipal = professional
	}

	g.Info("Enriquecimento lead obra_id=%s: owner_tel=%t prof_tel=%t contacts=%d",
		obraID, ownerTel != "", profTel != "", len(contacts))

	propsMap, err := propertiesMap(req.Record.Get("properties"))
	if err != nil {
		g.Warn("Erro ao ler properties do lead %s: %v", req.Record.Id, err)
		propsMap = map[string]any{}
	}

	propsMap["obra"] = g.M(
		"owner", owner,
		"professional", professional,
		"address", cast.ToString(obra["address"]),
		"bairro", cast.ToString(obra["bairro"]),
		"city", cidade,
		"state", uf,
		"size", obra["size"],
		"start_date", cast.ToString(obra["start_date"]),
		"end_date", cast.ToString(obra["end_date"]),
		"telefone", telefonePrincipal,
	)

	// Legado (campanhas / telas antigas)
	propsMap["contato_nome"] = nomePrincipal
	propsMap["contato_telefone"] = telefonePrincipal
	propsMap["contato_email"] = emailPrincipal
	propsMap["contato_cidade"] = cidade
	propsMap["contato_uf"] = uf

	if len(contacts) > 0 {
		propsMap["contacts"] = contacts
	}

	req.Record.Set("properties", propsMap)
	if err := req.SaveRecord(); err != nil {
		g.Warn("Erro ao salvar properties do lead %s: %v", req.Record.Id, err)
		return
	}
	g.Info("Lead %s enriquecido: tel=%t email=%t contacts=%d",
		req.Record.Id, telefonePrincipal != "", emailPrincipal != "", len(contacts))
}

// buscarTelefoneParaLead busca telefone no core.db (prioriza mesma cidade/UF).
func buscarTelefoneParaLead(nome, cidade, uf string) string {
	nome = strings.TrimSpace(nome)
	if nome == "" {
		return ""
	}

	sql := `
		WITH prep AS (
			SELECT
				telefone,
				cidade,
				uf,
				poder_aquisitivo,
				row_number() OVER(PARTITION BY telefone ORDER BY COALESCE(poder_aquisitivo, 1) DESC) as row_num
			FROM core.core_obras_plus_phone
			WHERE nome = {:nome}
		)
		SELECT telefone
		FROM prep
		WHERE row_num = 1
		ORDER BY
			CASE WHEN uf = {:uf} AND cidade = {:cidade} THEN 1 ELSE 2 END ASC,
			COALESCE(poder_aquisitivo, 1) DESC,
			telefone ASC
		LIMIT 1
	`

	boundSQL := store.BindSQL(sql, map[string]any{
		"nome":   nome,
		"cidade": cidade,
		"uf":     uf,
	})

	data, err := store.MainDB.Query(boundSQL)
	if err != nil {
		g.Warn("Erro ao buscar telefone para %s: %v", nome, err)
		return ""
	}

	recs := data.RecordsCasted(true)
	if len(recs) == 0 {
		return ""
	}

	return cast.ToString(recs[0]["telefone"])
}

// buscarEmailParaLead busca email no core.db
func buscarEmailParaLead(nome, cidade, uf string) string {
	sql := `
		WITH prep AS (
			SELECT
				email,
				cidade,
				uf,
				poder_aquisitivo,
				row_number() OVER(PARTITION BY email ORDER BY COALESCE(poder_aquisitivo, 1) DESC) as row_num
			FROM core.core_obras_plus_email
			WHERE nome = {:nome}
		)
		SELECT email
		FROM prep
		WHERE row_num = 1
		ORDER BY
			CASE WHEN uf = {:uf} AND cidade = {:cidade} THEN 1 ELSE 2 END ASC,
			poder_aquisitivo DESC
		LIMIT 1
	`
	
	boundSQL := store.BindSQL(sql, map[string]any{
		"nome":   nome,
		"cidade": cidade,
		"uf":     uf,
	})
	
	g.Debug("Query email para nome=%s: %s", nome, boundSQL)
	
	data, err := store.MainDB.Query(boundSQL)
	if err != nil {
		g.Warn("Erro ao buscar email para %s: %v", nome, err)
		return ""
	}
	
	recs := data.RecordsCasted(true)
	g.Debug("Email query retornou %d registros para nome=%s", len(recs), nome)
	
	if len(recs) == 0 {
		return ""
	}
	
	email := cast.ToString(recs[0]["email"])
	g.Info("Email encontrado para %s: %s", nome, email)
	return email
}
