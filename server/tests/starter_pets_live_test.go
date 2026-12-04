package tests

import (
    "os"
    "testing"

    "sa/server/internal/proto"
)

func TestStarterPetsLive(t *testing.T) {
    url := os.Getenv("STARTER_TEST_URL")
    if url == "" {
        t.Skip("set STARTER_TEST_URL")
    }
    disabled := os.Getenv("STARTER_TEST_DISABLE_FISH") == "1"
    names := []string{"乌力乌力", "凯比", "克克尔", "威伯"}
    if disabled {
        names[1] = ""
    }
    c := dial(t, url)
    defer c.conn.CloseNow()
    c.send(&proto.Register{Account: "startertest", Password: testPw, Secret: testSecret})
    if msg := c.expect("AuthResult"); msg["ok"] != true {
        t.Fatalf("register: %v", msg)
    }
    c.expect("ServerList")
    c.send(&proto.SelectLine{ID: 1})
    c.expect("LineSelected")
    for town, want := range names {
        create := validCreate("starter" + itoa(town))
        create.Hometown = town
        c.send(create)
        result := c.expect("CharCreateResult")
        if result["ok"] != true {
            t.Fatalf("create town %d: %v", town, result)
        }
        c.expect("CharListResult")
        for login := 0; login < 2; login++ {
            c.send(&proto.CharEnter{ID: num(result, "id")})
            msg := c.expect("Pets")
            pets, _ := msg["pets"].([]any)
            if want == "" {
                if len(pets) != 0 {
                    t.Fatalf("town %d: unwanted pet %v", town, pets)
                }
            } else {
                if len(pets) != 1 {
                    t.Fatalf("town %d: got %v, want one pet", town, pets)
                }
                pet := pets[0].(map[string]any)
                if pet["name"] != want || num(pet, "level") != 1 || pet["canRename"] != true {
                    t.Fatalf("town %d: pet mismatch: %v", town, pet)
                }
            }
            c.expect("EnterFloor")
            c.send(&proto.Logout{})
            c.expect("CharListResult")
        }
        t.Logf("town %d: %q", town, want)
    }
}
