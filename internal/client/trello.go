package client

import (
	"context"
	"encoding/json"
	"fmt"
)

// TrelloBoard é o vínculo de um projeto com um quadro do Trello. Os campos do
// conflito passam crus: o cliente só os devolve ao servidor no PUT .../map.
type TrelloBoard struct {
	ProjectID      int64           `json:"project_id"`
	AccountID      int64           `json:"account_id"`
	BoardID        string          `json:"board_id"`
	BoardName      string          `json:"board_name"`
	SendEnabled    bool            `json:"send_enabled"`
	DryRun         bool            `json:"dry_run"`
	Conflict       json.RawMessage `json:"conflict"`
	ConflictColumn json.RawMessage `json:"conflict_column"`
	ConflictText   json.RawMessage `json:"conflict_text"`
	ConflictPeople json.RawMessage `json:"conflict_people"`
	ImportedAt     json.RawMessage `json:"imported_at"`
}

// TrelloList é uma lista do quadro e o destino dela no Cockpit; Column nil é
// lista pendente.
type TrelloList struct {
	ProjectID int64   `json:"project_id"`
	ListID    string  `json:"list_id"`
	Name      string  `json:"name"`
	Column    *string `json:"column"`
	Primary   bool    `json:"primary"`
	Closed    bool    `json:"closed"`
}

// TrelloMember é um membro do quadro e o responsável do Cockpit que ele vira.
type TrelloMember struct {
	ProjectID int64  `json:"project_id"`
	MemberID  string `json:"member_id"`
	Username  string `json:"username"`
	FullName  string `json:"full_name"`
	Assignee  string `json:"assignee"`
}

// TrelloState é a resposta de GET /api/projects/{id}/trello.
type TrelloState struct {
	Connected bool           `json:"connected"`
	Board     *TrelloBoard   `json:"board"`
	Lists     []TrelloList   `json:"lists"`
	Members   []TrelloMember `json:"members"`
	Linked    int            `json:"linked"`
}

// TrelloMapList e TrelloMapMember são os itens do corpo de PUT .../map.
type TrelloMapList struct {
	ListID  string  `json:"list_id"`
	Column  *string `json:"column"`
	Primary bool    `json:"primary"`
}

type TrelloMapMember struct {
	MemberID string `json:"member_id"`
	Assignee string `json:"assignee"`
}

// TrelloMapBody é o corpo de PUT /api/projects/{id}/trello/map.
type TrelloMapBody struct {
	Lists    []TrelloMapList            `json:"lists"`
	Members  []TrelloMapMember          `json:"members"`
	Conflict map[string]json.RawMessage `json:"conflict"`
}

// TrelloState devolve o vínculo do projeto com o Trello (connected=false se não houver).
func (c *Client) TrelloState(ctx context.Context, projectID int64) (TrelloState, error) {
	var s TrelloState
	return s, c.Do(ctx, "GET", fmt.Sprintf("/api/projects/%d/trello", projectID), nil, &s)
}

// TrelloSaveMap grava o mapa de listas, membros e conflito e devolve o estado novo.
func (c *Client) TrelloSaveMap(ctx context.Context, projectID int64, body TrelloMapBody) (TrelloState, error) {
	var s TrelloState
	return s, c.Do(ctx, "PUT", fmt.Sprintf("/api/projects/%d/trello/map", projectID), body, &s)
}
