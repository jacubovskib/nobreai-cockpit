package accounts

import (
	"errors"
	"io/fs"
	"os"
	"strings"
	"time"
)

// ZshInit é o script do `nobre shell-init zsh`: em cada troca de pasta (e ao
// abrir o shell), lê o mapa em mapPath e ajusta CLAUDE_CONFIG_DIR pela
// entrada mais funda, com as mesmas regras de ReadMap e Lookup. Só zsh puro,
// sem processo externo. Um CLAUDE_CONFIG_DIR que o próprio gancho não definiu
// nunca é apagado.
func ZshInit(mapPath string) string {
	return strings.ReplaceAll(zshScript, "@MAP@", shQuote(mapPath))
}

// shQuote põe s entre aspas simples para o shell.
func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

const zshScript = `# nobre contas: troca a conta do Claude (CLAUDE_CONFIG_DIR) pela pasta do projeto.
typeset -g _NOBRE_CONTAS_MAP=@MAP@
_nobre_conta() {
  emulate -L zsh
  setopt extended_glob
  local map=$_NOBRE_CONTAS_MAP line proj conf best= best_conf=
  local -i found=0
  if [[ -r $map ]]; then
    while IFS= read -r line || [[ -n $line ]]; do
      line=${line##[[:space:]]#}; line=${line%%[[:space:]]#}
      [[ -z $line || $line == '#'* ]] && continue
      proj=${line%%$'\t'*}
      conf=
      [[ $line == *$'\t'* ]] && conf=${line#*$'\t'}
      proj=${proj##[[:space:]]#}; proj=${proj%%[[:space:]]#}
      conf=${conf##[[:space:]]#}; conf=${conf%%[[:space:]]#}
      [[ $proj == '~' || $proj == '~/'* ]] && proj=$HOME${proj#'~'}
      [[ $conf == '~' || $conf == '~/'* ]] && conf=$HOME${conf#'~'}
      while [[ $proj == */ && $proj != / ]]; do proj=${proj%/}; done
      while [[ $conf == */ && $conf != / ]]; do conf=${conf%/}; done
      [[ $proj == /* ]] || continue
      [[ -z $conf || $conf == /* ]] || continue
      if [[ $PWD == $proj || $PWD == ${proj%/}/* ]] && (( ! found || ${#proj} > ${#best} )); then
        best=$proj best_conf=$conf found=1
      fi
    done < $map
  fi
  if (( found )) && [[ -n $best_conf ]]; then
    export CLAUDE_CONFIG_DIR=$best_conf
    typeset -g _NOBRE_CONTA_SET=$best_conf
  elif [[ -n ${_NOBRE_CONTA_SET-} ]]; then
    [[ ${CLAUDE_CONFIG_DIR-} == $_NOBRE_CONTA_SET ]] && unset CLAUDE_CONFIG_DIR
    unset _NOBRE_CONTA_SET
  fi
}
autoload -Uz add-zsh-hook
add-zsh-hook chpwd _nobre_conta
_nobre_conta
`

const (
	zshrcBegin = "# >>> nobre contas >>>"
	zshrcEnd   = "# <<< nobre contas <<<"
)

// ZshrcStatus diz se o bloco do gancho está no arquivo (ausente = não).
func ZshrcStatus(zshrc string) (bool, error) {
	b, err := os.ReadFile(zshrc)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return strings.Contains(string(b), zshrcBegin), nil
}

// InstallZshrc acrescenta ao arquivo o bloco marcado que carrega o gancho
// (eval "$(<nobreBin> shell-init zsh)"); já instalado, não faz nada. Antes de
// mudar, guarda uma cópia em <arquivo>.nobre-<data>.bak.
func InstallZshrc(zshrc, nobreBin string, now time.Time) error {
	b, err := os.ReadFile(zshrc)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if strings.Contains(string(b), zshrcBegin) {
		return nil
	}
	perm, err := backupZshrc(zshrc, b, now)
	if err != nil {
		return err
	}
	s := string(b)
	if s != "" && !strings.HasSuffix(s, "\n") {
		s += "\n"
	}
	s += zshrcBegin + "\neval \"$(" + shQuote(nobreBin) + " shell-init zsh)\"\n" + zshrcEnd + "\n"
	return writeAtomic(zshrc, []byte(s), perm)
}

// RemoveZshrc tira o bloco marcado (e só ele), com cópia antes.
func RemoveZshrc(zshrc string, now time.Time) error {
	b, err := os.ReadFile(zshrc)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	s := string(b)
	i := strings.Index(s, zshrcBegin)
	if i < 0 {
		return nil
	}
	j := strings.Index(s[i:], zshrcEnd)
	if j < 0 {
		return errors.New("bloco do nobre sem o marcador de fim em " + zshrc + "; corrija à mão")
	}
	end := i + j + len(zshrcEnd)
	if end < len(s) && s[end] == '\n' {
		end++
	}
	perm, err := backupZshrc(zshrc, b, now)
	if err != nil {
		return err
	}
	return writeAtomic(zshrc, []byte(s[:i]+s[end:]), perm)
}

// backupZshrc grava a cópia (se havia arquivo) e devolve a permissão a manter.
func backupZshrc(zshrc string, b []byte, now time.Time) (os.FileMode, error) {
	fi, err := os.Stat(zshrc)
	if err != nil {
		return 0o644, nil
	}
	bak := zshrc + ".nobre-" + now.Format("20060102-150405") + ".bak"
	if err := os.WriteFile(bak, b, fi.Mode().Perm()); err != nil {
		return 0, err
	}
	return fi.Mode().Perm(), nil
}
