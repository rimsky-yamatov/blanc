package check

import "strings"

// reachable は f から呼び出しをたどって到達できる関数の集合を返す。
// f 自身は、再帰によって戻ってこられる場合にだけ含まれる。
func reachable(f *FuncInfo) map[*FuncInfo]bool {
	seen := map[*FuncInfo]bool{}
	var walk func(*FuncInfo)
	walk = func(g *FuncInfo) {
		for _, callee := range g.Calls {
			if !seen[callee] {
				seen[callee] = true
				walk(callee)
			}
		}
	}
	walk(f)
	return seen
}

// ===== 4. 呼び出しグラフの検査 =====

// checkCallGraph は次の 2 つを検査する。
//
//  1. 再帰:rec のない関数は静的領域に引数とローカル変数を置くので、
//     自分自身を(間接的にでも)呼び出せない。
//  2. 割り込みとの競合:main と割り込みハンドラ(および割り込みどうし)は、
//     いつでも互いを中断できる。両方から呼ばれる非 rec 関数は、
//     中断された側の静的領域を壊してしまう。
func (c *checker) checkCallGraph() {
	for _, f := range c.info.Funcs {
		if f.Decl == nil || f.Rec {
			continue
		}
		if reachable(f)[f] {
			c.errorf(f.Pos, "%s は自分自身を(間接的に)呼び出しています。再帰する関数は rec fn にしてください", f.DisplayName())
		}
	}

	var roots []*FuncInfo
	if c.info.Main != nil {
		roots = append(roots, c.info.Main)
	}
	for _, f := range c.info.Funcs {
		if f.Handler != "" {
			roots = append(roots, f)
		}
	}
	reach := make([]map[*FuncInfo]bool, len(roots))
	for i, r := range roots {
		reach[i] = reachable(r)
		reach[i][r] = true
	}
	// 利用元の名前を数える。ユーザーの関数と、共有資源の擬似関数の両方が対象。
	usersOf := func(f *FuncInfo) []string {
		var users []string
		for i, r := range roots {
			if reach[i][f] {
				users = append(users, r.DisplayName())
			}
		}
		return users
	}
	for _, f := range c.info.Funcs {
		if f.Decl == nil || f.Rec {
			continue
		}
		if users := usersOf(f); len(users) >= 2 {
			c.errorf(f.Pos, "%s は %s から呼ばれています。割り込みで中断されると引数とローカル変数が壊れるので、rec fn にしてください",
				f.DisplayName(), strings.Join(users, " と "))
		}
	}
	for _, r := range c.info.Resources {
		if r.Pseudo != pseudoResource {
			continue
		}
		if users := usersOf(r); len(users) >= 2 {
			c.errorf(r.Pos, "%s が %s の両方から行われています。PPU のアドレスや DMA の状態が壊れるので、どちらか一方だけから行ってください",
				r.DisplayName(), strings.Join(users, " と "))
		}
	}

	// wait_vblank は、割り込みハンドラの中(から呼ばれる関数)では使えない。
	reported := map[*FuncInfo]bool{}
	for i, r := range roots {
		if r.Handler == "" {
			continue
		}
		for _, g := range c.info.Funcs { // 宣言順に回して、エラーの順序を固定する
			if !reach[i][g] {
				continue
			}
			for _, callee := range g.Calls {
				if callee.Pseudo == pseudoWait && !reported[g] {
					reported[g] = true
					c.errorf(g.Pos, "%s は割り込みハンドラ(%s)から呼ばれる経路で wait_vblank を呼んでいます。割り込みの中で VBlank を待つと止まってしまいます",
						g.DisplayName(), r.DisplayName())
				}
			}
		}
	}
}
