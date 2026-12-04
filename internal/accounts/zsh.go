package accounts

import "strings"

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
