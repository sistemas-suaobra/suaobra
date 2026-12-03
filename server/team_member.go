package server

import (
	"encoding/json"
	"strings"

	"github.com/flarco/g"
	"github.com/labstack/echo/v5"
	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/models"
	"github.com/pocketbase/pocketbase/tools/types"
	"github.com/spf13/cast"
)

const deactivatedAccountMessage = "Esta conta está desativada."

func propertiesMap(raw any) (map[string]any, error) {
	if raw == nil {
		return map[string]any{}, nil
	}

	props := map[string]any{}
	switch value := raw.(type) {
	case map[string]any:
		return value, nil
	case types.JsonRaw:
		if len(value) == 0 {
			return props, nil
		}
		if err := json.Unmarshal(value, &props); err != nil {
			return nil, err
		}
	case []byte:
		if len(value) == 0 {
			return props, nil
		}
		if err := json.Unmarshal(value, &props); err != nil {
			return nil, err
		}
	case string:
		if strings.TrimSpace(value) == "" || value == "null" {
			return props, nil
		}
		if err := json.Unmarshal([]byte(value), &props); err != nil {
			return nil, err
		}
	default:
		encoded, err := json.Marshal(value)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(encoded, &props); err != nil {
			return nil, err
		}
	}

	if props == nil {
		props = map[string]any{}
	}
	return props, nil
}

func activeFromProperties(raw any) bool {
	props, err := propertiesMap(raw)
	if err != nil {
		return true
	}
	active, ok := props["active"]
	if !ok || active == nil {
		return true
	}
	return cast.ToBool(active)
}

func UserIsActive(record *models.Record) bool {
	if record == nil {
		return true
	}
	return activeFromProperties(record.Get("properties"))
}

func userIsAdmin(record *models.Record) bool {
	if record == nil {
		return false
	}
	props, err := propertiesMap(record.Get("properties"))
	if err != nil {
		return false
	}
	return cast.ToBool(props["is_admin"])
}

// lockUserPrivilegesOnAPIWrite impede auto-promoção a platform admin / gerente
// via PATCH/POST em /api/collections/user. Promoções legítimas usam Dao
// (team/set-manager) ou o admin UI do PocketBase.
func lockUserPrivilegesOnAPIWrite(record, original *models.Record) error {
	if record == nil {
		return nil
	}

	props, err := propertiesMap(record.Get("properties"))
	if err != nil {
		return apis.NewBadRequestError("properties inválidas", err)
	}

	keepAdmin := false
	keepManager := false
	if original != nil {
		origProps, origErr := propertiesMap(original.Get("properties"))
		if origErr != nil {
			return apis.NewBadRequestError("properties inválidas", origErr)
		}
		keepAdmin = cast.ToBool(origProps["is_admin"])
		keepManager = original.GetBool("manager")
	}

	props["is_admin"] = keepAdmin
	record.Set("manager", keepManager)
	record.Set("properties", props)
	return nil
}

func RejectDeactivatedRecord(record *models.Record) error {
	if record == nil || UserIsActive(record) {
		return nil
	}
	return apis.NewForbiddenError(deactivatedAccountMessage, nil)
}

func setInvitePending(record *models.Record, pending bool) error {
	if record == nil {
		return nil
	}
	props, err := propertiesMap(record.Get("properties"))
	if err != nil {
		return err
	}
	if pending {
		props["invite_pending"] = true
	} else {
		delete(props, "invite_pending")
	}
	record.Set("properties", props)
	return nil
}

// AcceptTeamInviteOnAuth remove o status pendente no primeiro login após o convite.
func AcceptTeamInviteOnAuth(dao interface {
	SaveRecord(record *models.Record) error
}, record *models.Record) error {
	if record == nil {
		return nil
	}
	props, err := propertiesMap(record.Get("properties"))
	if err != nil || !cast.ToBool(props["invite_pending"]) {
		return nil
	}
	delete(props, "invite_pending")
	record.Set("properties", props)
	return dao.SaveRecord(record)
}

func RejectDeactivatedAuth(c echo.Context) error {
	record, _ := c.Get(apis.ContextAuthRecordKey).(*models.Record)
	return RejectDeactivatedRecord(record)
}

// TeamSetActive desativa ou reativa alguém que continua na equipe.
func TeamSetActive(c echo.Context) error {
	req := NewRequest(c)
	if req.Error != nil {
		return ErrJSON(401, req.Error, "error creating request")
	}

	if err := req.ValidatePayload("user_id", "active"); err != nil {
		return ErrJSON(400, err, "error validating payload")
	}

	auth := req.AuthRecord()
	if auth == nil || (!auth.GetBool("manager") && !userIsAdmin(auth)) {
		return ErrJSON(403, g.Error("apenas gerentes podem desativar alguém da equipe"))
	}

	teamID := cast.ToString(auth.Get("team_id"))
	userID := req.Payload.String("user_id")
	active := req.Payload.Bool("active")

	if userID == auth.Id {
		return ErrJSON(400, g.Error("você não pode desativar a própria conta"))
	}

	record, err := req.Dao().FindRecordById("user", userID)
	if err != nil {
		return ErrJSON(404, err, "usuário não encontrado")
	}

	if cast.ToString(record.Get("team_id")) != teamID {
		return ErrJSON(403, g.Error("usuário não pertence a esta equipe"))
	}

	if userIsAdmin(record) && !userIsAdmin(auth) {
		return ErrJSON(403, g.Error("não é possível desativar um administrador"))
	}

	props, err := propertiesMap(record.Get("properties"))
	if err != nil {
		return ErrJSON(500, err, "erro ao ler os dados do usuário")
	}
	props["active"] = active
	record.Set("properties", props)
	if err := req.Dao().SaveRecord(record); err != nil {
		return ErrJSON(500, err, "erro ao atualizar o acesso do usuário")
	}

	message := "Usuário desativado"
	if active {
		message = "Usuário ativado"
	}
	return c.JSON(200, g.M("message", message))
}
