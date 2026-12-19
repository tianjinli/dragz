package migrations

import "testing"

func TestEmbeddedMigrationsAreOrderedAndUnique(t *testing.T) {
	files, err := List()
	if err != nil {
		t.Fatal(err)
	}
	if len(files) < 1 {
		t.Fatalf("expected the core baseline migration, got %d files", len(files))
	}
	for i := 1; i < len(files); i++ {
		if files[i].Version <= files[i-1].Version {
			t.Fatalf("versions out of order: %s then %s", files[i-1].Version, files[i].Version)
		}
		if files[i].Prefix == files[i-1].Prefix {
			t.Fatalf("prefix %s reused by %s and %s", files[i].Prefix, files[i-1].Version, files[i].Version)
		}
	}
}

func TestAssembleRejectsDuplicatePrefix(t *testing.T) {
	_, err := Assemble([]File{
		{Version: "047_drop_generic_dicts", Prefix: "047"},
		{Version: "047_file_asset_menu", Prefix: "047"},
	})
	if err == nil {
		t.Fatal("expected a duplicate prefix to be rejected")
	}
}

func TestParseRejectsBadName(t *testing.T) {
	if _, err := Parse("047_File.sql", "SELECT 1"); err == nil {
		t.Fatal("expected an uppercase name to be rejected")
	}
	if _, err := Parse("47_short.sql", "SELECT 1"); err == nil {
		t.Fatal("expected a short prefix to be rejected")
	}
}
