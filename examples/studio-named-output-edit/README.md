# Synthetic named-output editing

Open [workspace.json](workspace.json) and run Preview. The visible
branch `local.chosen@1.0.0` outputs `value` from its first ordinary
`text.trim` step, producing "one". The sibling branch uses the
independent synthetic input " unchanged " and returns "unchanged".

In Studio's named-definition editor, add the `text.trim@1.0.0`
atom as a step called `inserted` and explicitly bind its `text`
port to `inputs.second` (input is " два "). Adding the atom alone
does not change the output reference. Select the existing output
`value` and change its source to `$steps.inserted`. After the
next explicit Preview, the main branch returns "два", while the
sibling remains "unchanged". Undo the last visual edit to restore
the previous output reference, not the added atom.

For transparent comparison, [flow-inserted.loom](flow-inserted.loom)
represents the state after adding the atom; [flow-edited.loom](flow-edited.loom)
represents the subsequent output change. Their independent expected
outputs are saved as [expected-inserted.json](expected-inserted.json)
and [expected-edited.json](expected-edited.json). The original
Workspace is deliberately the unedited starting point. The shared
checker validates all three formula states, not the Studio editor
mutation endpoint or undo UI.
