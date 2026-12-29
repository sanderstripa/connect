package core

import (
 "os"
 "path/filepath"
 "testing"
 "time"
)

func TestHourlyMigrationPreservesLegacyDays(t *testing.T) {
 path := filepath.Join(t.TempDir(), "usage.json")
 if err := os.WriteFile(path, []byte(`{"version":1,"days":[{"date":"2026-12-29","tx":100,"rx":200}]}`),0600); err != nil { t.Fatal(err) }
 days := loadUsageHistory(path)
 if len(days)!=1 || len(days[0].Hours)!=0 { t.Fatal("invented history") }
 now := time.Date(2026,12,29,23,59,0,0,time.FixedZone("local",5*3600))
 b := &Backend{usageDays:days}
 b.recordUsageDeltaLocked(now, 10,20,0,0,0,0)
 b.recordUsageDeltaLocked(now.Add(time.Second), 2,3,0,0,0,0)
 b.recordUsageDeltaLocked(now.Add(time.Minute), 5,7,0,0,0,0)
 if err := saveUsageHistory(path,b.usageDays); err!=nil { t.Fatal(err) }
 got:=loadUsageHistory(path)
 if len(got)!=2 || got[0].Tx!=112 || got[0].Rx!=223 || len(got[0].Hours)!=1 || got[0].Hours[0].Tx!=12 || got[0].Hours[0].Rx!=23 || len(got[1].Hours)!=1 || got[1].Rx!=7 { t.Fatalf("unexpected migration %+v",got) }
}

func TestRepeatedHourHasDistinctBuckets(t *testing.T) {
 a:=time.Date(2026,10,25,2,30,0,0,time.FixedZone("summer",7200))
 b:=time.Date(2026,10,25,2,30,0,0,time.FixedZone("winter",3600))
 days:=[]UsageDay{{Date:usageDayKey(a)}}
 addUsageHour(days,a,1,1)
 addUsageHour(days,b,2,2)
 if len(days[0].Hours)!=2 || days[0].Hours[0].At.Equal(days[0].Hours[1].At) { t.Fatal("merged distinct DST hours") }
}
