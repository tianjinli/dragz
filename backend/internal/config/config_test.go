package config

import "testing"

func TestSchedulerLocationDefaultsToProcessZone(t *testing.T) {
	location, err := Config{}.SchedulerLocation()
	if err != nil {
		t.Fatalf("empty location: %v", err)
	}
	if location == nil || location.String() != "Local" {
		t.Fatalf("location = %v, want Local", location)
	}
}

func TestSchedulerLocationLoadsIANAName(t *testing.T) {
	location, err := (Config{Asynq: AsynqConf{Location: "Asia/Shanghai"}}).SchedulerLocation()
	if err != nil {
		t.Fatalf("Asia/Shanghai: %v", err)
	}
	if location == nil || location.String() != "Asia/Shanghai" {
		t.Fatalf("location = %v, want Asia/Shanghai", location)
	}
}

func TestSchedulerLocationRejectsUnknownZone(t *testing.T) {
	if _, err := (Config{Asynq: AsynqConf{Location: "Mars/Olympus_Mons"}}).SchedulerLocation(); err == nil {
		t.Fatal("expected an error for an unknown IANA zone")
	}
}
