package main

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
)

// professionClients are the clients patchProfessionBattle was read against and
// played with, two targets of one striker included, by the SHA-256 of battle.js
// in the form professionClientDigest brings it to: the official ones, and the H5
// builds by the commit that first had their client/src/battle.ts. A client that
// is not here keeps its battle screen without the professions, whole (#2774).
//
// Every change to client/src/battle.ts makes a new client.
// TestClientProfessionKnowsThisBuild then fails and prints the line to add; add
// it once TestClientProfessionStrikeSeam passes with it. Do not add a client
// that was put together for a test.
var professionClients = map[string]string{
	"2db6730cf9aa60ceb63aa99f2bfc43ea5abc4cbb053bb008b2a20d32df842449": "ccf8ae05",
	"d5e7a810ff3e89c227a94bf5856f7513d6908a9117ce337230be7a61804e516f": "v0.2.3, b28455eb",
	"d8de426443dbb23bf07c5b7196282d2d8c52a85d561129bd518d2daeb5b048e0": "e4685114",
	"14d7bd30c2e7ed4f7a94c783e900d75f9ef41f6540f0bd58e9fe20dd3488b189": "v0.2.4",
	"0a0b7bf74ab6b8b8a0a2585cc2893cb04afa88f3302297061a3fa6128bba91d3": "c29e751a",
	"954c61a327b90d61bf54228b93e4cc98739f19f970304cc6a38f7ca8831cfdf3": "d495a82d",
	"81fcdd3f4c2dd370f14022be3dcddfd0fec3c0860fd5bc84f1560439d3067074": "c8e1efa9",
	"33f5544d71445ebf9a2441602d17ed97b9bc17889a5bc8ef8f3e967b53f01163": "4f86e18d",
	"6ba75e79c9e73d656d01942f2c2ece4ad3e751d529f8cd04f612d2e8eeafc5c1": "1a9dcda4",
	"ce65669f72071313482d5e4aa40ad7aaf8ebbd3d3bbf1eebb0d4b262ca4dcd82": "df368894",
	"74fbd27a174360f0d16913ac060b4e897344b87107bbfcc7f22d38afc47b4a4b": "1fffe012",
	"686d1fd524dd065558c026397b7b8f0e94bc1998f64a176946680702b0323586": "8310d5b5",
	"ef8fc509fb5de7eb9f4950d860ffb8fcc8150a956eabd799f035c604bd950da8": "b806ad6a",
	"008b6fdb7162714ccb564a86825d9358a1c390cc15e52e33ae4f86a2c82cfcfb": "208c68a9",
	"d5abdd8e5e186d7a0d2082ee7c4e041466b0f57fdd79b7d9dc596d4959f97c62": "0e9f03eb",
	"d5992669dccd38df83b584bc40ecdb9896f06121550e793ef49fb2c3ff059193": "c5275b97",
	"6f932e4e2e1148a93e0a84858583528f691fdc07c9598613ebbc509c713af58b": "56d00b6a",
	"12b58b9c2adaa0ee3a6fdaf5d9e93fafbd5886e3e35c88d09e973ae1b5bf36dd": "1661bd72",
	"4375945a81eec0a41b4876a0983b2daf3ae72a1f17a3603b063a16308af8d0a8": "c574cbc7",
	"5872a495649e53ddf00b9e782326d1dcb4202dbdd10e402ad7e58956235f1bdd": "26b26f4a",
	"e156e91015099e9fa80fb8853f84ae67419d83f226595894c0d3c8ce2ce5fdd6": "4322c64d",
	"ee3b1e48f234785782b9d513e4bf764cb8e335ce9a44eb4d7d4f38243ce35e7e": "c87e95fd",
	"ebcf4b0f975e60934567043f05be02781019b029adee7734d82d8f88f4095382": "2a065c1d",
	"28383149402479bd6b09c9d696e155fc2f8bf1c49181614b9d97ceb05d03b8a9": "010a1c70",
	"b577d58b0efba7b8373a177faaeeaf8d8acfd6aad4dd2615ce592ca3fb040840": "ba771c01",
	"52cb3b35c3fd4413ad604358824f984ddd213b010798f6a7d23210cef7ba770f": "b7d44e5b",
	"558043540f6fa1650ee6f5f4801057e77fe534a2a2716c57f76596eed6a90b57": "3bc622a5",
	"ee0b9bba06442b982759ec230f0dde7e08706a24afb8853075d73188b8800fb0": "64d277ee",
	"e68441ea3a8b3c172e0bedce3db8147d416ef94cf2ce9fc916292183aa320858": "0ed79e82",
	"5c5ccac70e096f58901f5f38469f6ca1cb57884143dc92d5fbe2bf70d7d27f3e": "4c2c03d8",
	"fe3cbed35b39581d9a21d8d13399a5ffeafddd2aae10fa612b7a93ed9c0a2c73": "d111439f",
	"ca1dd92e5d88d1f832e28c9b85decc1c2a778f250553c8942d1819f88eab5113": "0d94b16e",
	"e0da99d8c04bb7c291392e11e3fffca158d090381a1fec852a564cd7d26634b3": "ad901f62",
	"f828ea3d0ca71e42b6b9f0c6fc9f888fe4de1c925de0a476830e2edd318a0f6a": "1e757578",
	"e30d06c27064a9f7cc93f67b9a35897652918881191117818702083f85a6aee8": "2acd8823",
	"0ccf4bd5b1f7ec703da9238f4fa204e9cce90c75adf2a69d739bdf154e2cf9a0": "9eec0f39",
	"02d912ff0ae4ab6a10e8b890dcb5b401c6ab1c0f0f8e2d8cbf7c9377d2adaa2c": "f57f56c4",
	"e8eb283797e5301144aa0d2ad6756cfe804192beaa8f4505acdc86b405b70c80": "d7fe2795",
	"dae27b6fa17e592da7d59d5fe091829648782dd38a913bb77c64c0aa2ef3acec": "b38215a8",
}

// professionClientDigest is what professionClients lists dist/battle.js under.
// Only three things may differ from the client that was played, each in its own
// place: the stamps client/build.mjs puts on imports, the mark patchPetOut
// adds, and the loyalty that a battle pet may carry along.
func professionClientDigest(source []byte) string {
	source = patchPetOut(source)
	if plain := replaceClientScript(source, `atk: pet.info.atk, loyalty: pet.info.loyalty, skills: pet.info.skills`,
		`atk: pet.info.atk, skills: pet.info.skills`); plain != nil {
		source = plain
	}
	sum := sha256.Sum256(moduleStamp.ReplaceAll(source, []byte(`$1"`)))
	return hex.EncodeToString(sum[:])
}

// moduleStamp is the stamp of any import of an H5 build, a time in base 36.
var moduleStamp = regexp.MustCompile(`(?m)^(import \{[^{}"'\n]*\} from "\./[\w.]+\.js)\?v=[0-9a-z]+"`)
