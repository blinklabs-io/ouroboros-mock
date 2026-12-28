// Copyright 2026 Blink Labs Software
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Command gen-ledger-state writes the encoded form of
// fixtures.ConwayLedgerState.
package main

import (
	"flag"
	"log"
	"os"

	"github.com/blinklabs-io/ouroboros-mock/fixtures"
)

func main() {
	out := flag.String("out", "", "output file")
	flag.Parse()
	raw, err := fixtures.ConwayLedgerState().Encode()
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(*out, raw, 0o644); err != nil { // #nosec G306 -- committed fixture
		log.Fatal(err)
	}
}
