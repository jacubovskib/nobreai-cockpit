// Command fakeagent é o agente falso dos testes de internal/api onde um script
// sh não roda (o CreateProcess do Windows só executa binários). O que ele faz
// vem do arquivo "<executável>.json" ao lado: o produto escolhe argumentos e
// ambiente.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/term"
)

type spec struct {
	Mode       string // args, cat, sh, echo, exit, claudeauth, writearg, envout, rtk
	Format     string // echo
	Out        string // writearg, envout
	ArgsOut    string // envout: grava os argumentos (um por linha)
	FailResume string // envout: se o arquivo existir e receber --resume, sai com 1
	Fail       string // rtk: se o arquivo existir, init falha
	Settings   string // rtk
	Hook       string // rtk: settings.json depois de ativar
	Gain       string // rtk: saída do gain; "" = gain falha
}

func main() {
	exe, err := os.Executable()
	check(err)
	b, err := os.ReadFile(exe + ".json")
	check(err)
	var s spec
	check(json.Unmarshal(b, &s))
	args := os.Args[1:]
	switch s.Mode {
	case "exit":
	case "args":
		fmt.Printf("ARGS=%s RESUME=%s\n", strings.Join(args, " "), os.Getenv("NOBRE_RESUME"))
		time.Sleep(30 * time.Second)
	case "cat":
		cat(len(args) > 0 && args[0] == "-v")
	case "sh":
		sh(args[1]) // -c <script>
	case "echo":
		fmt.Println(expand(s.Format))
	case "writearg":
		check(os.WriteFile(s.Out, []byte(args[1]), 0o644))
	case "envout": // grava "$CLAUDE_CONFIG_DIR|$NOBRE_RESUME" e espera
		if s.FailResume != "" && len(args) > 0 && args[0] == "--resume" {
			if b, err := os.ReadFile(s.FailResume); err == nil {
				want := strings.TrimSpace(string(b))
				if want == "" || want == "1" || want == os.Getenv("CLAUDE_CONFIG_DIR") {
					os.Exit(1)
				}
			}
		}
		check(os.WriteFile(s.Out, []byte(os.Getenv("CLAUDE_CONFIG_DIR")+"|"+os.Getenv("NOBRE_RESUME")+"\n"), 0o644))
		if s.ArgsOut != "" {
			check(os.WriteFile(s.ArgsOut, []byte(strings.Join(args, "\n")+"\n"), 0o644))
		}
		time.Sleep(30 * time.Second)
	case "claudeauth":
		claudeAuth(args)
	case "rtk":
		rtk(s, args)
	default:
		check(fmt.Errorf("modo desconhecido %q", s.Mode))
	}
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(99)
	}
}

// raw desliga o eco e a edição de linha, quando a entrada é um terminal.
func raw() { _, _ = term.MakeRaw(int(os.Stdin.Fd())) }

// cat devolve a entrada; com -v mostra os caracteres de controle como ^X.
func cat(visible bool) {
	raw()
	if visible {
		fmt.Print("cat-pronto ")
	}
	buf := make([]byte, 4096)
	for {
		n, err := os.Stdin.Read(buf)
		data := buf[:n]
		if bytes.IndexByte(data, 3) >= 0 { // Ctrl+C em modo cru
			os.Exit(130)
		}
		if visible {
			var out []byte
			for _, c := range data {
				switch {
				case c == '\r' || c == '\n':
					out = append(out, '\r', '\n')
				case c < 0x20:
					out = append(out, '^', c+0x40)
				default:
					out = append(out, c)
				}
			}
			data = out
		}
		os.Stdout.Write(data)
		if err != nil {
			return
		}
	}
}

// sh entende só o que os testes usam: printf, echo, sleep, exit, stty e o laço
// das 400 linhas.
func sh(script string) {
	if strings.Contains(script, "while ") {
		time.Sleep(500 * time.Millisecond)
		for i := range 400 {
			fmt.Printf("linha%d\n", i)
		}
		return
	}
	for _, cmd := range strings.Split(script, ";") {
		f := strings.Fields(cmd)
		if len(f) == 0 {
			continue
		}
		switch f[0] {
		case "printf":
			if f[1] == "'%080d'" {
				fmt.Printf("%080d", 0)
			} else {
				fmt.Print(f[1])
			}
		case "echo":
			fmt.Println(strings.Join(f[1:], " "))
		case "sleep":
			secs, err := strconv.ParseFloat(f[1], 64)
			check(err)
			time.Sleep(time.Duration(secs * float64(time.Second)))
		case "exit":
			code, err := strconv.Atoi(f[1])
			check(err)
			os.Exit(code)
		case "stty":
			raw()
		default:
			check(fmt.Errorf("comando desconhecido %q", f[0]))
		}
	}
}

// expand troca $VAR, ${VAR}, ${VAR-padrão} e $(pwd).
func expand(format string) string {
	wd, err := os.Getwd()
	check(err)
	return os.Expand(strings.ReplaceAll(format, "$(pwd)", wd), func(name string) string {
		name, def, _ := strings.Cut(name, "-")
		if v, ok := os.LookupEnv(name); ok {
			return v
		}
		return def
	})
}

func claudeAuth(args []string) {
	dir := os.Getenv("CLAUDE_CONFIG_DIR")
	cmd := strings.Join(args[:min(2, len(args))], " ")
	switch cmd {
	case "auth status":
		if _, err := os.Stat(dir + "/LOGADA"); dir == "" || err == nil {
			fmt.Println(`{"loggedIn":true,"email":"eu@x.com","orgName":"Org","subscriptionType":"max","orgId":"segredo","authMethod":"claude.ai"}`)
			return
		}
		fmt.Println(`{"loggedIn":false,"authMethod":"none"}`)
		os.Exit(1)
	case "auth login":
		check(os.WriteFile(dir+"/LOGADA", nil, 0o644))
		third := ""
		if len(args) > 2 {
			third = args[2]
		}
		fmt.Printf("LOGIN [%s] %s\n", dir, third)
	default:
		fmt.Println(expand("C=[${CLAUDE_CONFIG_DIR-unset}]"))
	}
}

func rtk(s spec, args []string) {
	if len(args) == 0 {
		return
	}
	all := strings.Join(args, " ")
	switch args[0] {
	case "--version":
		fmt.Println("rtk 1.2.0")
	case "gain":
		if s.Gain == "" {
			fmt.Println("boom")
			os.Exit(1)
		}
		fmt.Println(s.Gain)
	case "init":
		if _, err := os.Stat(s.Fail); err == nil {
			fmt.Println("falhou")
			os.Exit(1)
		}
		switch {
		case strings.Contains(all, "--dry-run"):
			fmt.Println("prévia")
		case strings.Contains(all, "--uninstall"):
			check(os.WriteFile(s.Settings, []byte("{}\n"), 0o644))
			fmt.Println("removido")
		default:
			check(os.WriteFile(s.Settings, []byte(s.Hook+"\n"), 0o644))
			fmt.Println("feito")
		}
	}
}
