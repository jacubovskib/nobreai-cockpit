// Command fakeconfluence sobe o Confluence Cloud simulado de
// internal/knowledge/confluencetest num endereço fixo, para o roteiro ponta a
// ponta com um nobred isolado (NOBRE_CONFLUENCE_INSECURE_LOOPBACK=1). Nunca
// fala com um Confluence de verdade.
//
// Vem com os espaços ENG e OPS e três páginas sintéticas em ENG (101, 102 e
// 103). O controle é o do simulado, só do próprio computador e sem login:
//
//	curl -X POST http://127.0.0.1:7592/_fake/bump?id=102   # texto todo novo
//	curl -X POST http://127.0.0.1:7592/_fake/close         # fora do ar
//
// /_fake/delete, /_fake/forbid e /_fake/fail também existem (veja o
// comentário de confluencetest.Fake). SIGINT ou SIGTERM encerram.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/nobretech/nobreai-cockpit/internal/knowledge/confluencetest"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:7592", "endereço em que o simulado escuta (só do próprio computador)")
	email := flag.String("email", "", "único e-mail aceito no login (vazio: qualquer Basic auth)")
	token := flag.String("token", "", "único API token aceito no login (com -email)")
	flag.Parse()
	if (*email == "") != (*token == "") {
		fmt.Fprintln(os.Stderr, "fakeconfluence: use -email e -token juntos, ou nenhum dos dois")
		os.Exit(2)
	}

	f := confluencetest.NewServer()
	if *email != "" {
		f.Auth(*email, *token)
	}
	for _, p := range pages() {
		f.AddPage(p)
	}
	if err := f.Start(*addr); err != nil {
		log.Fatalf("fakeconfluence: %v", err)
	}
	log.Printf("fakeconfluence: Confluence simulado em %s (espaços ENG e OPS; páginas 101, 102 e 103)", f.URL())

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()
	f.Close()
	log.Printf("fakeconfluence: encerrado")
}

// pages são as páginas sintéticas do espaço ENG: uma com seções, uma que o
// roteiro troca (102) e uma filha da primeira.
func pages() []confluencetest.FakePage {
	return []confluencetest.FakePage{
		{ID: "101", Title: "Arquitetura de pagamentos", SpaceKey: "ENG", ADF: doc(
			para("O serviço de pagamento recebe os pedidos da loja e fala com o adquirente por uma fila."),
			heading("Limites"),
			para("O pagamento por pix tem limite de 5 mil reais por transação; acima disso, a loja oferece boleto."),
			para("O pagamento com cartão passa pela análise de risco antes de ir ao adquirente."),
			heading("Falhas"),
			para("Quando o adquirente não responde em 10 segundos, o pagamento volta para a fila e tenta de novo três vezes."),
		)},
		{ID: "102", Title: "Runbook de pagamento fora do ar", SpaceKey: "ENG", ADF: doc(
			para("Com o pagamento fora do ar, confira primeiro o painel do adquirente e o tamanho da fila."),
			para("Se a fila passar de mil pedidos, avise o plantão e pause as campanhas de desconto."),
		)},
		{ID: "103", Title: "Glossário de pagamentos", SpaceKey: "ENG", Ancestors: []string{"101"}, ADF: doc(
			para("Adquirente é a empresa que processa o pagamento com cartão junto às bandeiras."),
			para("Estorno é a devolução do pagamento ao cliente, total ou parcial."),
		)},
	}
}

type node = map[string]any

func doc(content ...node) []byte {
	b, err := json.Marshal(node{"version": 1, "type": "doc", "content": content})
	if err != nil {
		panic(err)
	}
	return b
}

func para(text string) node {
	return node{"type": "paragraph", "content": []node{{"type": "text", "text": text}}}
}

func heading(text string) node {
	return node{"type": "heading", "attrs": node{"level": 2}, "content": []node{{"type": "text", "text": text}}}
}
