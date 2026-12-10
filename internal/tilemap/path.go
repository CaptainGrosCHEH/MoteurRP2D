package tilemap

import "container/heap"

// Coûts de déplacement : 10 en ligne droite, 14 en diagonale (≈ 10·√2).
const (
	costStraight = 10
	costDiagonal = 14
)

// DefaultMaxNodes limite le travail d'une recherche (cases examinées).
const DefaultMaxNodes = 20_000

var neighbours = [8]struct{ dx, dy, cost int }{
	{1, 0, costStraight}, {-1, 0, costStraight}, {0, 1, costStraight}, {0, -1, costStraight},
	{1, 1, costDiagonal}, {1, -1, costDiagonal}, {-1, 1, costDiagonal}, {-1, -1, costDiagonal},
}

// FindPath cherche le plus court chemin de from à to (A*, 8 directions,
// sans couper les coins). Le chemin renvoyé exclut from et inclut to ; il
// est vide si from == to. ok vaut false si to est inaccessible ou si la
// recherche dépasse maxNodes cases examinées (0 = DefaultMaxNodes).
// Le résultat est déterministe : mêmes entrées, même chemin.
func (m *Map) FindPath(from, to Cell, maxNodes int) (path []Cell, ok bool) {
	if !m.InBounds(from) || !m.Walkable(to) {
		return nil, false
	}
	if from == to {
		return []Cell{}, true
	}
	if maxNodes <= 0 {
		maxNodes = DefaultMaxNodes
	}
	n := m.Width * m.Height
	gScore := make([]int, n)
	for i := range gScore {
		gScore[i] = -1
	}
	parent := make([]int32, n)
	closed := make([]bool, n)
	start, goal := m.index(from), m.index(to)
	gScore[start] = 0
	parent[start] = -1

	open := &nodeHeap{}
	seq := 0
	heap.Push(open, node{idx: start, f: octile(from, to), h: octile(from, to), seq: seq})
	expanded := 0
	for open.Len() > 0 {
		cur := heap.Pop(open).(node)
		if closed[cur.idx] {
			continue
		}
		if cur.idx == goal {
			return m.rebuild(parent, goal), true
		}
		closed[cur.idx] = true
		expanded++
		if expanded > maxNodes {
			return nil, false
		}
		c := Cell{cur.idx % m.Width, cur.idx / m.Width}
		for _, nb := range neighbours {
			next := Cell{c.X + nb.dx, c.Y + nb.dy}
			if !m.Walkable(next) {
				continue
			}
			// Pas de coin coupé : en diagonale, les deux cases adjacentes
			// doivent être libres.
			if nb.dx != 0 && nb.dy != 0 &&
				(!m.Walkable(Cell{c.X + nb.dx, c.Y}) || !m.Walkable(Cell{c.X, c.Y + nb.dy})) {
				continue
			}
			ni := m.index(next)
			if closed[ni] {
				continue
			}
			g := gScore[cur.idx] + nb.cost
			if gScore[ni] >= 0 && g >= gScore[ni] {
				continue
			}
			gScore[ni] = g
			parent[ni] = int32(cur.idx)
			h := octile(next, to)
			seq++
			heap.Push(open, node{idx: ni, f: g + h, h: h, seq: seq})
		}
	}
	return nil, false
}

func (m *Map) rebuild(parent []int32, goal int) []Cell {
	var rev []Cell
	for i := goal; parent[i] != -1; i = int(parent[i]) {
		rev = append(rev, Cell{i % m.Width, i / m.Width})
	}
	path := make([]Cell, len(rev))
	for i, c := range rev {
		path[len(rev)-1-i] = c
	}
	return path
}

// octile est l'estimation de distance compatible avec les coûts 10/14.
func octile(a, b Cell) int {
	dx, dy := abs(a.X-b.X), abs(a.Y-b.Y)
	return costStraight*(dx+dy) + (costDiagonal-2*costStraight)*min(dx, dy)
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

type node struct {
	idx, f, h, seq int
}

// nodeHeap : file de priorité par f, puis h (plus proche du but), puis
// ordre d'insertion (déterminisme).
type nodeHeap []node

func (h nodeHeap) Len() int { return len(h) }
func (h nodeHeap) Less(i, j int) bool {
	if h[i].f != h[j].f {
		return h[i].f < h[j].f
	}
	if h[i].h != h[j].h {
		return h[i].h < h[j].h
	}
	return h[i].seq < h[j].seq
}
func (h nodeHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }
func (h *nodeHeap) Push(x any)   { *h = append(*h, x.(node)) }
func (h *nodeHeap) Pop() any {
	old := *h
	x := old[len(old)-1]
	*h = old[:len(old)-1]
	return x
}
