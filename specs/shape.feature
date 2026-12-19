Feature: The shape of a change, drawn from its imports
  Prefix: SHAPE
  The review shows a map of the parts of the code a pull request touches and how they connect, before and after. Docket draws it from the code itself: it reads the imports in the base and head checkouts, compares the two graphs, keeps what the change touches plus one import away, folds it into at most 12 boxes, and puts each box in one of three lanes by rule. The same code always draws the same map.
  The agent only names and groups: it can give a group of files one name, add boxes imports cannot see (a table, a queue, a cache, an outside service), and add the lines imports cannot see, each citing the line of code that makes it. Docket checks every one of those against the code, and a brief whose shape does not hold up goes back to the agent like any other problem.

  Terms:
    source file: a file Docket reads imports from: Go (".go"), TypeScript and JavaScript (".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs") and Python (".py"), and not a test or generated file by the size rules
    module: a source file, except in Go, where a module is the folder of its package
    module name: a module's path without its file extension; a Go module's name is its folder
    outside package: an import that resolves to no file in the repository
    touched module: a module holding a file the diff changes, adds or deletes
    box: one part of the map: a module, a folder of folded modules, or a group the agent names
    lane: "in", "logic" or "stores"; on the page they read In, Logic, and Stores and outside
    status: "same", "new", "changed" or "removed"
    line: an arrow from one box to another: an import between their modules, or an inferred line the agent adds
    chain repo: four TypeScript files "src/a.ts", "src/b.ts", "src/c.ts" and "src/d.ts", where a imports b, b imports c and c imports d, the same at base and head
    the demo's webhook retry change: the demo pull request acme/payments-api#4127

  Rule: R1 Docket reads each source file's imports and resolves them to files in the repository; an import it cannot resolve to a file is an outside package, and outside packages are never boxes
    Always: relative TypeScript and JavaScript imports try the path as written, then each source extension, then an index file in that folder
    Always: a Go import under the module path in "go.mod" resolves to that folder
    Always: Python resolves dotted names from the repository root, and leading dots from the importing file's folder
    Always: TypeScript, JavaScript and Python are read by a scanner that skips comments, strings and template strings, and Go by Go's own parser, so only real import statements count

    @SHAPE-001 @unit
    Scenario Outline: Imports that resolve to a module
      Given a repository holding <files>
      When Docket reads its imports
      Then the module <from> imports <to>
      Examples:
        | row | files                                                                                             | from       | to              |
        | a   | "src/a.ts imports './b' and src/b.ts"                                                             | "src/a"    | "src/b"         |
        | b   | "src/a.ts imports './lib' and src/lib/index.ts"                                                   | "src/a"    | "src/lib/index" |
        | c   | "web/app.jsx imports '../src/b.js' and src/b.js"                                                  | "web/app"  | "src/b"         |
        | d   | "go.mod for module example.com/m, cmd/m/main.go imports 'example.com/m/store' and store/store.go" | "cmd/m"    | "store"         |
        | e   | "app/main.py has 'from .util import x' and app/util.py"                                           | "app/main" | "app/util"      |
        | f   | "app/main.py has 'import app.db' and app/db.py"                                                   | "app/main" | "app/db"        |

    @SHAPE-002 @unit
    Scenario Outline: Imports that are outside packages
      Given a repository holding <files>
      When Docket reads its imports
      Then the module <from> imports no module
      And it uses the outside package <outside>
      Examples:
        | row | files                                                                               | from       | outside                   |
        | a   | "src/a.ts imports 'react'"                                                          | "src/a"    | "react"                   |
        | b   | "src/a.ts imports '@aws-sdk/client-sqs'"                                            | "src/a"    | "@aws-sdk/client-sqs"     |
        | c   | "go.mod for module example.com/m, store/store.go imports 'github.com/jackc/pgx/v5'" | "store"    | "github.com/jackc/pgx/v5" |
        | d   | "app/main.py has 'import requests'"                                                 | "app/main" | "requests"                |

    @SHAPE-003 @unit
    Scenario Outline: Tests and generated files are not modules
      Given a repository holding "src/a.ts" and <file>, which imports "./a"
      When Docket reads its imports
      Then the modules are "src/a"
      Examples:
        | row | file                 |
        | a   | "src/a.test.ts"      |
        | b   | "src/__tests__/b.ts" |
        | c   | "src/generated/b.ts" |

    @SHAPE-019 @unit
    Scenario Outline: Text that only looks like an import
      Given a repository holding "src/b.ts" and "src/a.ts" whose only mention of "./b" is <text>
      When Docket reads its imports
      Then the module "src/a" imports no module
      Examples:
        | row | text                                           |
        | a   | "a line comment: // import { b } from './b'"   |
        | b   | "a block comment: /* import './b' */"          |
        | c   | "a template string: `import { b } from './b'`" |
        | d   | "a string: 'import b from ./b'"                |

  Rule: R2 The map keeps every touched module, and every module one import away from one, at base or at head
    Not: a module two imports away from every touched module is on the map
    Always: a removed import counts, so a module the change stopped using is still on the map

    @SHAPE-004 @unit
    Example: One import out, both ways
      Given the chain repo
      When the diff changes "src/b.ts"
      Then the boxes are "src/a, src/b, src/c"

    @SHAPE-005 @unit
    Example: An import removed at head still counts
      Given the chain repo, where at head b no longer imports c
      When the diff changes "src/b.ts"
      Then the boxes are "src/a, src/b, src/c"

  Rule: R3 A map has at most 12 boxes: past that, Docket folds modules that share a folder into one box for the folder, one folder at a time, until it fits
    Always: Docket folds a folder holding two or more boxes; it picks a folder with no touched module first, then the deepest, then the one holding the most boxes, then the first by path
    Always: a folded box is named for its folder and holds every file of the modules folded into it
    Not: a group the agent names is folded

    @SHAPE-006 @unit
    Scenario Outline: Folding until the map fits
      Given a repository where "src/hub.ts" imports <count> files, "src/x/f1.ts" and so on, and "src/hub.ts" is the only touched file
      When the map is drawn
      Then the map has <boxes> boxes
      And the boxes include <box>
      Examples:
        | row | count | boxes | box        |
        | a   | 11    | 12    | "src/x/f1" |
        | b   | 12    | 2     | "src/x"    |

    @SHAPE-007 @unit
    Example: Untouched folders fold first
      Given a repository where "src/hub.ts" imports "src/a/f1.ts" to "src/a/f6.ts" and "src/b/f1.ts" to "src/b/f6.ts", and the diff changes "src/hub.ts" and "src/a/f1.ts"
      When the map is drawn
      Then the boxes are "src/a/f1, src/a/f2, src/a/f3, src/a/f4, src/a/f5, src/a/f6, src/b, src/hub"

  Rule: R4 Each box has a status, and each import line a status, from comparing base and head
    Always: a box whose modules are all only at head is "new"; all only at base, "removed"; holding a touched module, "changed"; otherwise "same"
    Always: an import line only at head is "new", only at base "removed", at both "same"

    @SHAPE-008 @unit
    Scenario Outline: Box status
      Given the chain repo, and at head <change>
      When the map is drawn for a diff of <diff>
      Then the box <box> is <status>
      Examples:
        | row | change                            | diff                    | box     | status    |
        | a   | "src/e.ts is added, b imports it" | "src/b.ts and src/e.ts" | "src/e" | "new"     |
        | b   | "src/c.ts is deleted"             | "src/b.ts and src/c.ts" | "src/c" | "removed" |
        | c   | "src/b.ts is edited"              | "src/b.ts"              | "src/b" | "changed" |
        | d   | "src/b.ts is edited"              | "src/b.ts"              | "src/a" | "same"    |

    @SHAPE-009 @unit
    Scenario Outline: Line status
      Given the chain repo, and at head <change>
      When the map is drawn for a diff of "src/b.ts" and "src/e.ts"
      Then the line from <from> to <to> is <status>
      Examples:
        | row | change                            | from    | to      | status    |
        | a   | "b also imports a new src/e.ts"   | "src/b" | "src/e" | "new"     |
        | b   | "b imports src/e.ts instead of c" | "src/b" | "src/c" | "removed" |
        | c   | "b also imports a new src/e.ts"   | "src/a" | "src/b" | "same"    |

  Rule: R5 Each box goes in a lane by rule: In for entry points, Stores and outside for code that talks to a database, queue, cache or outside service, and Logic for the rest
    Always: a module is In when it is a Go "main" package, when a folder in its path is "cmd", "cli", "api", "handlers" or "routes", or when its file is named "main", "server", "handler", "handlers", "router" or "routes"
    Always: a module is Stores and outside when it uses an outside package from Docket's list of database, queue, cache and cloud SDK packages
    Always: In wins over Stores and outside
    Always: a folded box takes the lane most of its modules have, and a tie goes to In, then Stores and outside, then Logic

    @SHAPE-010 @unit
    Scenario Outline: Lanes by rule
      Given a touched module <module> that uses <outside>
      When the map is drawn
      Then the box <name> is in the lane <lane>
      Examples:
        | row | module                    | outside               | name                   | lane     |
        | a   | "src/api/admin/replay.ts" | "nothing"             | "src/api/admin/replay" | "in"     |
        | b   | "src/cli/redeliver.ts"    | "nothing"             | "src/cli/redeliver"    | "in"     |
        | c   | "src/server.ts"           | "pg"                  | "src/server"           | "in"     |
        | d   | "src/lib/db.ts"           | "pg"                  | "src/lib/db"           | "stores" |
        | e   | "src/queue.ts"            | "@aws-sdk/client-sqs" | "src/queue"            | "stores" |
        | f   | "src/cache.py"            | "redis"               | "src/cache"            | "stores" |
        | g   | "src/retry.ts"            | "lodash"              | "src/retry"            | "logic"  |

  Rule: R6 The agent can name a group of files, which becomes one box named by the agent; Docket still sets its lane, status and lines
    Always: a group's paths are globs; "**" matches any number of folders
    Always: a group's kind is "entry point", "module" or "worker process", and "module" when it gives none
    Always: a group with paths counts as one module for R2: a module one import from any of its files is on the map when the group is touched
    Not: the lane the agent gives a group with paths is used

    @SHAPE-011 @unit
    Example: A group of files becomes one named box
      Given the chain repo, and the agent's group "the middle" with paths "src/b.ts" and "src/c.ts" and kind "worker process"
      When the map is drawn for a diff of "src/b.ts"
      Then the boxes are "src/a, the middle, src/d"
      And the box "the middle" is "changed"
      And the box "the middle" has the kind "worker process"
      And the line from "src/a" to "the middle" is "same"

  Rule: R7 The agent can add boxes imports cannot see: a table, queue, cache or outside service, with no paths; it gives their lane, status and a note, and they count toward the 12
    Always: such a box is in the lane "stores" when the agent gives no lane, and "same" when it gives no status

    @SHAPE-012 @unit
    Example: A table the change alters
      Given the chain repo, and the agent's group "webhook_events" of kind "table" with status "changed" and note "adds attempts"
      When the map is drawn for a diff of "src/b.ts"
      Then the box "webhook_events" is "changed"
      And the box "webhook_events" is in the lane "stores"
      And the box "webhook_events" has the note "adds attempts"

  Rule: R8 The agent can add lines imports cannot see; each names its two ends, says how they connect, and cites the line of code that makes it; the map draws it as inferred
    Always: an end names a group, a module or a source file, and the line attaches to whichever box holds it
    Always: an inferred line's status is "same" when the agent gives none
    Always: a "removed" line's citation is checked at base, and any other at head

    @SHAPE-013 @unit
    Example: An inferred line, with its citation
      Given the chain repo, and the agent's group "webhook_events" of kind "table", and the agent's line from "src/c.ts" to "webhook_events" that "writes", at "src/c.ts:1"
      When the map is drawn for a diff of "src/b.ts"
      Then the line from "src/c" to "webhook_events" is inferred, "writes", at "src/c.ts:1"

  Rule: R9 A shape that does not hold up goes back to the agent with every problem, each starting with "shape: "
    @SHAPE-014 @unit
    Scenario Outline: Shape problems
      Given the chain repo, the agent's group "webhook_events" of kind "table", and <change>
      When the shape is checked
      Then the problems include <problem>
      Examples:
        | row | change                                                       | problem                                                                                                       |
        | a   | "a second group named webhook_events"                        | "shape: group 'webhook_events' is named twice"                                                                |
        | b   | "a group with no name"                                       | "shape: groups[1] has no name"                                                                                |
        | c   | "a group named lib with paths 'lib/**'"                      | "shape: group 'lib' paths match no source file"                                                               |
        | d   | "webhook_events kind set to 'database'"                      | "shape: group 'webhook_events' kind must be table, queue, cache or outside, not 'database'"                   |
        | e   | "webhook_events lane set to 'middle'"                        | "shape: group 'webhook_events' lane must be in, logic or stores, not 'middle'"                                |
        | f   | "a line from 'src/zzz' to 'webhook_events', at 'src/c.ts:1'" | "shape: line from 'src/zzz' to 'webhook_events': 'src/zzz' is not a box or a source file"                     |
        | g   | "a line from 'src/c' to 'webhook_events' that 'deletes'"     | "shape: line from 'src/c' to 'webhook_events': kind must be calls, reads, writes or publishes, not 'deletes'" |
        | h   | "a line from 'src/c' to 'webhook_events', at 'src/c.ts:99'"  | "shape: line from 'src/c' to 'webhook_events': src/c.ts has no line 99 at head"                               |
        | i   | "a line from 'src/c' to 'webhook_events', at 'src/c.ts'"     | "shape: line from 'src/c' to 'webhook_events': at must be file:line, not 'src/c.ts'"                          |

    @SHAPE-015 @unit
    Example: A shape that holds up has no problems
      Given the chain repo, and the agent's group "webhook_events" of kind "table", and the agent's line from "src/c.ts" to "webhook_events" that "writes", at "src/c.ts:1"
      When the shape is checked
      Then the number of problems is 0

  Rule: R10 The review page carries the map, its boxes in lane order (In, Logic, Stores and outside) and by path within a lane
    Always: a group with paths sorts by its first path; a group with no paths sorts after the modules of its lane, by name
    @SHAPE-016 @api
    Example: The demo's webhook retry change has a map
      Given the demo's webhook retry change has been read
      When the reviewer opens its review
      Then its map has 12 boxes
      And the boxes in order are "src/api/admin/replay, src/cli/redeliver, src/delivery/backoff, src/delivery/deliver, src/delivery/store, src/delivery/types, src/lib/http, worker pool, web/dashboard/FailedEvents, src/lib/db, customer endpoints, webhook_events"

    @SHAPE-017 @api
    Scenario Outline: Boxes and lines on the demo's map
      Given the demo's webhook retry change has been read
      When the reviewer opens its review
      Then the box <box> is <status> in the lane <lane>
      Examples:
        | row | box                    | status    | lane     |
        | a   | "src/delivery/backoff" | "new"     | "logic"  |
        | b   | "src/delivery/deliver" | "changed" | "logic"  |
        | c   | "src/lib/db"           | "same"    | "stores" |
        | d   | "worker pool"          | "changed" | "logic"  |
        | e   | "webhook_events"       | "changed" | "stores" |

    @SHAPE-018 @api
    Example: The demo's inferred line
      Given the demo's webhook retry change has been read
      When the reviewer opens its review
      Then the line from "src/delivery/store" to "webhook_events" is inferred, "writes", at "src/delivery/store.ts:5"
      And the line from "src/delivery/deliver" to "src/delivery/backoff" is "new"

  Rule: R11 When a checkout has a SCIP index, the files the index covers take imports from it as well as from their import statements: a file imports every file that defines a symbol it references
    Always: a checkout's index is the ones Docket made for its commit, by R12; the checkout's own "index.scip" is read only when Docket made none
    Always: a symbol the index says is defined in a package outside the repository makes that package an outside package of the file
    Always: an import statement in a covered file still counts as in R1, so a package the indexer cannot see without the repository's dependencies installed is still an outside package
    Always: files the index does not cover are parsed as in R1
    Not: a symbol defined in the same file, or a local symbol, is an import
    Not: a document in the index whose file is not in the checkout is a module

    @SHAPE-020 @unit
    Example: A reference with no import statement still connects the files
      Given a repository holding "src/a.ts" and "src/b.ts" with no import statements, and an "index.scip" where "src/a.ts" references a symbol "src/b.ts" defines
      When Docket reads its imports
      Then the module "src/a" imports "src/b"

    @SHAPE-021 @unit
    Example: A symbol from a package outside the repository
      Given a repository holding "src/a.ts" with no import statements, and an "index.scip" where "src/a.ts" references a symbol of the npm package "pg" that no document defines
      When Docket reads its imports
      Then the module "src/a" imports no module
      And it uses the outside package "pg"

    @SHAPE-022 @unit
    Example: Files the index leaves out are parsed
      Given a repository holding "src/a.ts", "src/b.ts" and "app/main.py" which has "from app import util", "app/util.py", and an "index.scip" covering only "src/a.ts" and "src/b.ts"
      When Docket reads its imports
      Then the module "app/main" imports "app/util"

    @SHAPE-023 @unit
    Example: An import statement the index cannot see still counts
      Given a repository holding "src/a.ts" which has "import Pool from 'pg'", and an "index.scip" covering "src/a.ts" with no symbol of "pg"
      When Docket reads its imports
      Then it uses the outside package "pg"

    @SHAPE-024 @unit
    Example: Docket's own index wins over the checkout's
      Given a repository holding "src/a.ts", "src/b.ts" and "src/c.ts" with no import statements, an "index.scip" where "src/a.ts" references a symbol "src/b.ts" defines, and an index Docket made where "src/a.ts" references a symbol "src/c.ts" defines
      When Docket reads its imports
      Then the module "src/a" imports "src/c"
      And the module "src/a" does not import "src/b"

    @SHAPE-025 @unit
    Example: Indexes for two languages are read together
      Given a repository holding "src/a.ts", "src/b.ts", "app/main.py" and "app/util.py" with no import statements, an index Docket made where "src/a.ts" references a symbol "src/b.ts" defines, and a second index Docket made where "app/main.py" references a symbol "app/util.py" defines
      When Docket reads its imports
      Then the module "src/a" imports "src/b"
      And the module "app/main" imports "app/util"

  Rule: R12 Docket makes the SCIP indexes itself: before the agent reads a pull request, it indexes the base and head commits with each indexer it finds for a language the checkout holds, and keeps each index by repository and commit
    Always: the indexers are "scip-go" for Go, "scip-typescript" for TypeScript and JavaScript, and "scip-python" for Python, found on the user's PATH the way Docket finds the agent
    Always: a commit Docket already indexed is not indexed again, so pull requests that share a base commit share its index
    Always: an indexer that is not installed, fails, or runs past 5 minutes gives no index, and the files it would cover are read as in R1; the review goes on
    Always: a commit an indexer failed on is not indexed by that indexer again
    Always: Docket keeps the indexes of the 20 commits of a repository it used most recently, and deletes the rest
    Not: an index is written into the checkout, where the agent can read or change it
    Not: the run-code setting turns indexing off; an indexer reads the code and does not run it

    @SHAPE-026 @unit
    Scenario Outline: Which indexers run
      Given a checkout holding <files>, and the indexers <installed> installed
      When Docket indexes the commit
      Then it has indexes from <made>
      Examples:
        | row | files                          | installed                                  | made                              |
        | a   | "go.mod and main.go"           | "scip-go, scip-typescript and scip-python" | "scip-go"                         |
        | b   | "src/a.ts and app/main.py"     | "scip-go, scip-typescript and scip-python" | "scip-typescript and scip-python" |
        | c   | "web/app.jsx"                  | "scip-go, scip-typescript and scip-python" | "scip-typescript"                 |
        | d   | "go.mod, main.go and src/a.ts" | "scip-typescript"                          | "scip-typescript"                 |
        | e   | "README.md"                    | "scip-go, scip-typescript and scip-python" | "nothing"                         |

    @SHAPE-027 @unit
    Example: A commit is indexed once
      Given a checkout of commit "abc123" holding "src/a.ts", and "scip-typescript" installed
      When Docket indexes commit "abc123" of the same repository twice
      Then "scip-typescript" ran 1 time
      And both times it has indexes from "scip-typescript"

    @SHAPE-028 @unit
    Scenario Outline: An indexer that gives no index
      Given a checkout holding "src/a.ts", and "scip-typescript" installed, which <outcome>
      When Docket indexes the commit twice
      Then it has indexes from "nothing"
      And "scip-typescript" ran <runs> times
      Examples:
        | row | outcome                    | runs |
        | a   | "exits with an error"      | 1    |
        | b   | "runs past its time limit" | 1    |
        | c   | "writes no index"          | 1    |

    @SHAPE-029 @unit
    Scenario Outline: Old indexes are deleted
      Given a repository whose <count> commits Docket indexed, one after another
      When Docket indexes one more commit
      Then the first commit's index is <kept>
      Examples:
        | row | count | kept      |
        | a   | 19    | "kept"    |
        | b   | 20    | "deleted" |
