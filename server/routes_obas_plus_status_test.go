package server

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestMakeStatusCond_UsesJoinedLeadNotSubquery(t *testing.T) {
	cond := makeStatusCond([]string{"todos"})

	assert.Contains(t, cond, "coalesce(l.excluded_at, '') = ''")
	assert.NotContains(t, strings.ToLower(cond), "select obra_id from main.lead")
	assert.NotContains(t, strings.ToLower(cond), " not in (")
}

func TestMakeEtapaCond_Planejamento(t *testing.T) {
	cond := strings.ToLower(makeEtapaCond([]string{"planejamento"}))

	assert.Contains(t, cond, "date('now') < date(cop.start_date)")
	assert.NotContains(t, cond, "<= 0.33")
}

func TestMakeStatusCond_EmAndamento(t *testing.T) {
	cond := strings.ToLower(makeStatusCond([]string{"em-andamento"}))

	assert.Contains(t, cond, "execucao")
	assert.Contains(t, cond, "date(cop.start_date) <= date('now')")
	assert.Contains(t, cond, "cop.eff_end")
	assert.NotContains(t, cond, "current_date")
}

func TestMakeTypeCond(t *testing.T) {
	assert.Equal(t, "1=1", makeTypeCond(""))
	assert.Equal(t, "1=1", makeTypeCond("todos"))
	assert.Equal(t, "1=1", makeTypeCond("'; drop table core_obras_plus; --"))

	projeto := makeTypeCond("1 - PROJETO")
	assert.Contains(t, projeto, "like '1 - %'")
	assert.Contains(t, projeto, "like '%PROJETO%'")

	execucao := makeTypeCond("2 - EXECUCAO")
	assert.Contains(t, execucao, "like '2 - %'")
	assert.Contains(t, execucao, "like '%EXECUCAO%'")
	assert.Contains(t, execucao, "like '%EXECUÇÃO%'")

	gestao := makeTypeCond("3 - GESTAO")
	assert.Contains(t, gestao, "like '3 - %'")
	assert.Contains(t, gestao, "like '%GESTÃO%'")

	outros := strings.ToLower(makeTypeCond("outros"))
	assert.Contains(t, outros, "not like '1 - %'")
	assert.Contains(t, outros, "not like '5 - %'")
	assert.Contains(t, outros, "not like '%projeto%'")
	assert.NotContains(t, outros, "not like '6 - %'")
}

func TestMakeOrderSQL(t *testing.T) {
	desc, ok := makeOrderSQL("first_listing_date-desc,start_date-desc")
	assert.True(t, ok)
	assert.Equal(t, "first_listing_date DESC, start_date DESC, obra_number DESC", desc)

	asc, ok := makeOrderSQL("first_listing_date-asc,start_date-asc")
	assert.True(t, ok)
	assert.Equal(t, "first_listing_date ASC, start_date ASC, obra_number ASC", asc)

	sizeDesc, ok := makeOrderSQL("size-desc")
	assert.True(t, ok)
	assert.Equal(t, "size DESC, obra_number DESC", sizeDesc)

	_, ok = makeOrderSQL("first_listing_date-desc")
	assert.False(t, ok)
}

func TestMakeEtapaCond(t *testing.T) {
	todos := makeEtapaCond([]string{"todos"})
	assert.Equal(t, "1=1", todos)

	inicio := strings.ToLower(makeEtapaCond([]string{"inicio"}))
	assert.Contains(t, inicio, "not like '%projeto%'")
	assert.Contains(t, inicio, "date('now') < date(cop.start_date)")
	assert.Contains(t, inicio, "<= 0.33")
	assert.Contains(t, inicio, "cop.eff_end")
	assert.NotContains(t, inicio, "replace(")
	assert.NotContains(t, inicio, "stored_eff_end")

	estrutura := makeEtapaCond([]string{"estrutura"})
	assert.Contains(t, estrutura, "> 0.33")
	assert.Contains(t, estrutura, "<= 0.66")

	acabamento := makeEtapaCond([]string{"acabamento"})
	assert.Contains(t, acabamento, "> 0.66")

	finalizada := makeEtapaCond([]string{"finalizada"})
	assert.Contains(t, finalizada, "date('now') > date(")
	assert.Contains(t, finalizada, "cop.eff_end")
	assert.NotContains(t, finalizada, artBlobSQL())

	prazo := effectiveEndDateSQL()
	assert.Contains(t, prazo, "date(start_date, '+' ||")
	assert.Contains(t, prazo, "then 12")
	assert.Contains(t, prazo, "then 18")
	assert.Contains(t, prazo, "else 28")
	assert.Contains(t, prazo, "AVALIACAO")
	assert.Contains(t, prazo, "PROJETO ARQUITETONICO")
	assert.Contains(t, prazo, "art_blob")
	assert.NotContains(t, prazo, "size < 50")
	assert.NotContains(t, prazo, "replace(")

	assert.Contains(t, artBlobSQL(), "replace(")

	multi := makeEtapaCond([]string{"inicio", "estrutura"})
	assert.Contains(t, multi, " or ")
}

func TestBuscarTelefoneParaLeadSQL_IncludesCityUF(t *testing.T) {
	// Garante que a query de telefone projeta cidade/uf (evita parser/runtime
	// "no such column: uf" que fazia o enrich sempre devolver telefone vazio).
	src, err := os.ReadFile("routes_obas_plus.go")
	assert.NoError(t, err)
	body := string(src)
	idx := strings.Index(body, "func buscarTelefoneParaLead")
	assert.Greater(t, idx, -1)
	snippet := body[idx:]
	end := strings.Index(snippet, "\nfunc ")
	if end > 0 {
		snippet = snippet[:end]
	}
	assert.Contains(t, snippet, "cidade,")
	assert.Contains(t, snippet, "uf,")
	assert.Contains(t, snippet, "CASE WHEN uf = {:uf} AND cidade = {:cidade}")
}

func TestMakeStatusCond_VisitadaFavorita(t *testing.T) {
	visitada := makeStatusCond([]string{"ja-visitada"})
	assert.Contains(t, visitada, "l.visited_at > ''")
	assert.NotContains(t, strings.ToLower(visitada), "select obra_id")

	favorita := makeStatusCond([]string{"favorita"})
	assert.Contains(t, favorita, "l.favorited_at > ''")

	excluida := makeStatusCond([]string{"excluida"})
	assert.Contains(t, excluida, "l.excluded_at > ''")
	assert.NotContains(t, excluida, "coalesce(l.excluded_at, '') = ''")

	exportada := makeStatusCond([]string{"ja-exportada"})
	assert.Contains(t, exportada, "e.exported_at > ''")

	naoExportada := makeStatusCond([]string{"nao-exportada"})
	assert.Contains(t, naoExportada, "coalesce(e.exported_at, '') = ''")
}
