package api

import "testing"

func TestSplitPath(t *testing.T) {
	bucket, key, ok := splitPath("/photos/folder%2Fimage.jpg")
	if !ok || bucket != "photos" || key != "folder/image.jpg" {
		t.Fatalf("splitPath returned %q %q %v", bucket, key, ok)
	}
	if _, _, ok := splitPath("/"); ok {
		t.Fatal("splitPath accepted root as bucket path")
	}
}
func TestBucketNameValidation(t *testing.T) {
	for _, name := range []string{"photos", "my.bucket-1"} {
		if !bucketPattern.MatchString(name) {
			t.Errorf("valid name rejected: %s", name)
		}
	}
	for _, name := range []string{"A", "-bad", "bad_underscore", "../path"} {
		if bucketPattern.MatchString(name) {
			t.Errorf("invalid name accepted: %s", name)
		}
	}
}
