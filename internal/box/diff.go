package box

type Change struct {
	Name   string `json:"name"`
	Left   *File  `json:"left"`
	Right  *File  `json:"right"`
	Status string `json:"status"`
}

type Comparison struct {
	LeftUID    string   `json:"left_uid"`
	RightUID   string   `json:"right_uid"`
	SameUID    bool     `json:"same_uid"`
	LeftEntry  string   `json:"left_entry"`
	RightEntry string   `json:"right_entry"`
	Changes    []Change `json:"changes"`
}

func Diff(left, right Manifest) Comparison {
	d := Comparison{left.UID, right.UID, left.UID == right.UID, left.Entry, right.Entry, []Change{}}
	for _, pair := range pairs(left.byKey(), right.byKey()) {
		a, b := pair[0], pair[1]
		if (a.Deleted || a.Name == "") && (b.Deleted || b.Name == "") {
			continue
		}
		c := Change{Name: a.Name}
		if b.Name != "" {
			c.Name = b.Name
		}
		if a.Name != "" {
			c.Left = &a
		}
		if b.Name != "" {
			c.Right = &b
		}
		switch {
		case b.Deleted && !a.Deleted:
			c.Status = "deleted"
		case a.Deleted && !b.Deleted:
			c.Status = "revived"
		case c.Left == nil:
			c.Status = "added"
		case c.Right == nil:
			c.Status = "removed"
		case a.Name != b.Name || a.Revision != b.Revision || a.SHA256 != b.SHA256 || a.Size != b.Size:
			c.Status = "changed"
		case a.Present == b.Present:
			continue
		case a.Present:
			c.Status = "omitted"
		default:
			c.Status = "restored"
		}
		d.Changes = append(d.Changes, c)
	}
	return d
}
