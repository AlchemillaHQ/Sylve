// SPDX-License-Identifier: BSD-2-Clause

package container

import (
	"maps"
	"os"
	"path/filepath"
	"testing"
)

func TestReadEventsReportsChangedContainers(t *testing.T) {
	name := filepath.Join(t.TempDir(), "events.log")
	write := func(content string, flag int) {
		file, err := os.OpenFile(name, flag|os.O_WRONLY|os.O_CREATE, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		if _, err := file.WriteString(content); err != nil {
			t.Fatal(err)
		}
	}

	complete := `{"Name":"sylve-7","Status":"start","Type":"container","Attributes":{"io.sylve.ocid":"7"}}
{"Name":"sylve-7","Status":"start","Type":"container","Attributes":{"io.sylve.ocid":"7"}}
{"Name":"sylve-8","Status":"exec","Type":"container","Attributes":{"io.sylve.ocid":"8"}}
{"Name":"busybox","Status":"pull","Type":"image"}
`
	write(complete+`{"Name":"sylve-9","Status":"died","Type":"container","Attributes":{"io.sylve.ocid":"9"}}`, os.O_TRUNC)
	offset, changed, images := readEvents(name, 0)
	if offset != int64(len(complete)) || !maps.Equal(changed, map[uint]bool{7: true}) || !images {
		t.Fatalf("offset %d, changed %v, images %v", offset, changed, images)
	}

	write("\n", os.O_APPEND)
	if offset, changed, images = readEvents(name, offset); !maps.Equal(changed, map[uint]bool{9: true}) || images {
		t.Fatalf("partial line not read once complete: %v, images %v", changed, images)
	}

	write(`{"Name":"sylve-4","Status":"create","Type":"container","Attributes":{"io.sylve.ocid":"4"}}`+"\n", os.O_APPEND)
	if offset, changed, images = readEvents(name, offset); len(changed) != 0 || !images {
		t.Fatalf("a new container uses an image: %v, images %v", changed, images)
	}

	write(`{"Name":"sylve-3","Status":"remove","Type":"container","Attributes":{"io.sylve.ocid":"3"}}`+"\n", os.O_TRUNC)
	if _, changed, images = readEvents(name, offset); !maps.Equal(changed, map[uint]bool{3: true}) || !images {
		t.Fatalf("rotated log not reread: %v, images %v", changed, images)
	}
}
