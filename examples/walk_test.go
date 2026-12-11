package examples

import (
	"github.com/rimsky-yamatov/blanc/internal/ast"
	"github.com/rimsky-yamatov/blanc/internal/project"
)

// embedPaths はパッケージ内の embed "..." のパスをすべて集める。
func embedPaths(pkg *project.Package) []string {
	var paths []string
	for _, f := range pkg.Modules {
		for _, d := range f.Decls {
			if g, ok := d.(*ast.GlobalVar); ok {
				if e, ok := g.Value.(*ast.EmbedExpr); ok {
					paths = append(paths, e.Path)
				}
			}
		}
	}
	return paths
}
