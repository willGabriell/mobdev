package proxy

import "strings"

type directive struct {
	name    string
	sources []string
}

func parseCSP(policy string) []directive {
	var out []directive
	for part := range strings.SplitSeq(policy, ";") {
		f := strings.Fields(part)
		if len(f) == 0 {
			continue
		}
		out = append(out, directive{name: strings.ToLower(f[0]), sources: f[1:]})
	}
	return out
}

func find(ds []directive, name string) int {
	for i, d := range ds {
		if d.name == name {
			return i
		}
	}
	return -1
}

// allow acrescenta fontes à lista, trocando 'none' (que não combina com outras fontes).
func allow(sources []string, add ...string) []string {
	out := make([]string, 0, len(sources)+len(add))
	for _, s := range sources {
		if strings.ToLower(s) != "'none'" {
			out = append(out, s)
		}
	}
	for _, a := range add {
		if a == "" {
			continue
		}
		dup := false
		for _, s := range out {
			if strings.EqualFold(s, a) {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, a)
		}
	}
	return out
}

// rewriteCSP libera a origem do proxy em script-src e connect-src, preservando o resto
// da política. Devolve a política nova e o nonce encontrado (se houver) para a tag injetada.
// wsOrigin (ex.: wss://host) é somado ao connect-src porque Safaris antigos não tratam ws como 'self'.
func rewriteCSP(policy, wsOrigin string) (string, string) {
	ds := parseCSP(policy)
	def := find(ds, "default-src")

	nonce := ""
	for _, name := range []string{"script-src-elem", "script-src", "default-src"} {
		if i := find(ds, name); i >= 0 {
			for _, s := range ds[i].sources {
				if v, ok := strings.CutPrefix(s, "'nonce-"); ok && strings.HasSuffix(v, "'") {
					nonce = strings.TrimSuffix(v, "'")
					break
				}
			}
			break
		}
	}

	extend := func(name string, add ...string) {
		if i := find(ds, name); i >= 0 {
			ds[i].sources = allow(ds[i].sources, add...)
		} else if def >= 0 && (name == "script-src" || name == "connect-src") {
			ds = append(ds, directive{name: name, sources: allow(ds[def].sources, add...)})
		}
	}
	extend("script-src", "'self'")
	extend("script-src-elem", "'self'")
	extend("connect-src", "'self'", wsOrigin)

	parts := make([]string, len(ds))
	for i, d := range ds {
		parts[i] = strings.Join(append([]string{d.name}, d.sources...), " ")
	}
	return strings.Join(parts, "; "), nonce
}
