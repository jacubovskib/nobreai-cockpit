package codex

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/nobretech/nobreai-cockpit/internal/adapter"
)

var errInvalidHooks = errors.New("não é um JSON válido de ganchos do Codex; nada foi alterado")

// isOurs reconhece um comando de gancho do Cockpit: "<...>/nobre hook codex <Evento>".
func isOurs(cmd string) bool {
	i := strings.Index(cmd, hookMarker)
	return i >= 0 && adapter.IsNobreBinary(cmd[:i])
}

// hookEntry é a entrada do Cockpit para o evento: só type e command, sem
// timeout nem matcher, para a definição (e a aprovação) não mudar à toa.
func hookEntry(nobre, ev string) map[string]any {
	return map[string]any{"hooks": []any{map[string]any{
		"type": "command", "command": adapter.QuoteCommandBin(nobre) + hookMarker + ev,
	}}}
}

// loadHooks lê o hooks.json. Arquivo ausente ou vazio vira {}; JSON inválido
// vira erro que cita o arquivo.
func loadHooks(path string) (root map[string]any, raw []byte, exists bool, err error) {
	raw, err = os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]any{}, nil, false, nil
	}
	if err != nil {
		return nil, nil, false, err
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return map[string]any{}, raw, true, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&root); err != nil || root == nil || dec.More() {
		return nil, raw, true, invalidHooks(path)
	}
	return root, raw, true, nil
}

func invalidHooks(path string) error { return fmt.Errorf("%s %w", path, errInvalidHooks) }

// hooksOf devolve root["hooks"] (nil se ausente); erro se não for objeto.
func hooksOf(root map[string]any) (map[string]any, error) {
	v, present := root["hooks"]
	if !present || v == nil {
		return nil, nil
	}
	h, ok := v.(map[string]any)
	if !ok {
		return nil, errInvalidHooks
	}
	return h, nil
}

// entriesOf devolve a lista do evento; erro se não for lista.
func entriesOf(hooks map[string]any, ev string) ([]any, error) {
	cur, present := hooks[ev]
	if !present || cur == nil {
		return nil, nil
	}
	entries, ok := cur.([]any)
	if !ok {
		return nil, errInvalidHooks
	}
	return entries, nil
}

// ourCommands lista os comandos do Cockpit nas entradas, na ordem.
func ourCommands(entries []any) []string {
	var out []string
	for _, e := range entries {
		m, _ := e.(map[string]any)
		hs, _ := m["hooks"].([]any)
		for _, h := range hs {
			hm, _ := h.(map[string]any)
			if c, _ := hm["command"].(string); isOurs(c) {
				out = append(out, c)
			}
		}
	}
	return out
}

// stripOurs tira os ganchos do Cockpit das entradas. Entradas que ficam sem
// ganchos somem; as do usuário ficam como estavam.
func stripOurs(entries []any) []any {
	out := make([]any, 0, len(entries))
	for _, e := range entries {
		m, ok := e.(map[string]any)
		if !ok {
			out = append(out, e)
			continue
		}
		hs, ok := m["hooks"].([]any)
		if !ok {
			out = append(out, e)
			continue
		}
		kept := make([]any, 0, len(hs))
		for _, h := range hs {
			if hm, ok := h.(map[string]any); ok {
				if c, _ := hm["command"].(string); isOurs(c) {
					continue
				}
			}
			kept = append(kept, h)
		}
		switch {
		case len(kept) == len(hs):
			out = append(out, e)
		case len(kept) > 0:
			cp := make(map[string]any, len(m))
			for k, v := range m {
				cp[k] = v
			}
			cp["hooks"] = kept
			out = append(out, cp)
		}
	}
	return out
}

// mergeHooks põe a entrada do Cockpit em cada evento e devolve os eventos
// alterados; root é modificado. Um evento com exatamente um gancho nosso, já
// com o comando certo, fica como está (mesmo que o usuário tenha mexido nos
// outros campos dele).
func mergeHooks(root map[string]any, nobre string) ([]string, error) {
	hooks, err := hooksOf(root)
	if err != nil {
		return nil, err
	}
	if hooks == nil {
		hooks = map[string]any{}
	}
	var changed []string
	for _, ev := range hookEvents {
		entries, err := entriesOf(hooks, ev)
		if err != nil {
			return nil, err
		}
		want := adapter.QuoteCommandBin(nobre) + hookMarker + ev
		if cmds := ourCommands(entries); len(cmds) == 1 && cmds[0] == want {
			continue
		}
		hooks[ev] = append(stripOurs(entries), hookEntry(nobre, ev))
		changed = append(changed, ev)
	}
	if len(changed) > 0 {
		root["hooks"] = hooks
	}
	return changed, nil
}

// removeHooks tira os ganchos do Cockpit de todos os eventos e devolve os
// eventos alterados, em ordem; eventos e "hooks" que ficam vazios saem.
func removeHooks(root map[string]any) ([]string, error) {
	hooks, err := hooksOf(root)
	if err != nil || hooks == nil {
		return nil, err
	}
	var changed []string
	for ev, cur := range hooks {
		entries, ok := cur.([]any)
		if !ok || len(ourCommands(entries)) == 0 {
			continue
		}
		changed = append(changed, ev)
		if kept := stripOurs(entries); len(kept) > 0 {
			hooks[ev] = kept
		} else {
			delete(hooks, ev)
		}
	}
	sort.Strings(changed)
	if len(changed) > 0 && len(hooks) == 0 {
		delete(root, "hooks")
	}
	return changed, nil
}

// inspectHooks confere os ganchos instalados: eventos sem gancho do Cockpit,
// eventos com mais de um e os nobres citados (sem repetição, na ordem).
func inspectHooks(root map[string]any) (missing []string, extra bool, bins []string, err error) {
	hooks, err := hooksOf(root)
	if err != nil {
		return nil, false, nil, err
	}
	seen := map[string]bool{}
	for _, ev := range hookEvents {
		entries, err := entriesOf(hooks, ev)
		if err != nil {
			return nil, false, nil, err
		}
		cmds := ourCommands(entries)
		switch {
		case len(cmds) == 0:
			missing = append(missing, ev)
		case len(cmds) > 1:
			extra = true
		}
		for _, c := range cmds {
			b := adapter.UnquoteCommandBin(c[:strings.Index(c, hookMarker)])
			if !seen[b] {
				seen[b] = true
				bins = append(bins, b)
			}
		}
	}
	return missing, extra, bins, nil
}

// encodeHooks é o hooks.json com recuo de dois espaços e sem escapar &, < e >.
func encodeHooks(root map[string]any) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	_ = enc.Encode(root)
	return buf.Bytes()
}
