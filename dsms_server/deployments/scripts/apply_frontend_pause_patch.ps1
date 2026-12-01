$ErrorActionPreference = "Stop"
$f = "d:\script\dsms\dsms-server\web\login\assets\index-MUMb0d3A.js"
$bak = $f + ".bak_before_pause"
$UTF8 = [System.Text.UTF8Encoding]::new($false)
# Always refresh backup (overwrite)
Copy-Item $f $bak -Force
$c = [IO.File]::ReadAllText($f, $UTF8)
function Count-Match([string]$text, [string]$pat) {
  return ([regex]::Matches($text, [regex]::Escape($pat))).Count
}
function Write-Report([string]$msg) { Write-Host $msg }

# ============== Extract common CJK labels first =========================
# enabled/disabled from dp function
$dpSt = $c.IndexOf('function dp({status:e}){return e===1?i.jsx(jt,')
$searchStop = [Math]::Min($dpSt + 500, $c.Length)
$closer = '})}function '
$j = $c.IndexOf($closer, $dpSt, ($searchStop - $dpSt + 1))
if ($j -lt 0) { $closer2 = '})}function'; $j = $c.IndexOf($closer2, $dpSt, ($searchStop - $dpSt + 1)) }
$dpEnd = $j + 3
$old1 = $c.Substring($dpSt, $dpEnd - $dpSt)
$sep = $old1.LastIndexOf('):i.jsx(jt,')
$chipEnabled = $old1.Substring(0, $sep + 1)
$chipDisabledPart = $old1.Substring($sep + 2)
$lab1 = $chipEnabled.IndexOf('label:"')
$labEStart = $lab1 + 7
$labEEnd = $chipEnabled.IndexOf('"', $labEStart)
$enabledLabel = $chipEnabled.Substring($labEStart, $labEEnd - $labEStart)
$labD = $chipDisabledPart.IndexOf('label:"')
$labDStart = $labD + 7
$labDEnd = $chipDisabledPart.IndexOf('"', $labDStart)
$disabledLabel = $chipDisabledPart.Substring($labDStart, $labDEnd - $labDStart)
# "Pause" CJK label
$pauseWord = [string][char]0x6682 + [string][char]0x505C
# "All status" label from tasks status dropdown — extract dynamic
$allLabel = ""
# Look for tasks-page filter anchor:  sx:{width:110},children:[i.jsx(we,{value:"",children:"XXX"}) ...
$filterAnchor = 'onChange:k=>{y(k.target.value),p(1)},sx:{width:110},children:[i.jsx(we,{value:"",children:"'
$fa = $c.IndexOf($filterAnchor)
if ($fa -lt 0) { throw "tasks status filter anchor not found" }
$faLblStart = $fa + $filterAnchor.Length
$faLblEnd = $c.IndexOf('"', $faLblStart)
$allLabel = $c.Substring($faLblStart, $faLblEnd - $faLblStart)
Write-Report "Labels: enabled=[$enabledLabel] disabled=[$disabledLabel] pause=[$pauseWord] all=[$allLabel]"

# ============== 1. dp(): status chip =====================================
$c1 = Count-Match $c $old1
Write-Report "[1] dp matches: $c1"
if ($c1 -ne 1) { throw "patch1 failed: $c1" }
$pausedChip = "e===2?" + $chipEnabled.Replace('color:"success"', 'color:"warning"').Replace("label:`"$enabledLabel`"", "label:`"$pauseWord`"") + ":"
$new1 = $chipEnabled + $pausedChip + $chipDisabledPart
$c = $c.Replace($old1, $new1)
Write-Report "[1] applied (len $($old1.Length) -> $($new1.Length))"

# ============== 2. Status filter dropdown (use unique anchor) ==========
$old2 = $filterAnchor + $allLabel + '"}),i.jsx(we,{value:"1",children:"' + $enabledLabel + '"}),i.jsx(we,{value:"0",children:"' + $disabledLabel + '"})]})'
$c2 = Count-Match $c $old2
Write-Report "[2] filter (with onChange+sx anchor) matches: $c2"
if ($c2 -ne 1) { throw "patch2 failed: $c2" }
$new2 = $filterAnchor + $allLabel + '"}),i.jsx(we,{value:"1",children:"' + $enabledLabel + '"}),i.jsx(we,{value:"2",children:"' + $pauseWord + '"}),i.jsx(we,{value:"0",children:"' + $disabledLabel + '"})]})'
$c = $c.Replace($old2, $new2)
Write-Report "[2] applied"

# ============== 3. Task list row actions ================================
$editWord = [string][char]0x7F16 + [string][char]0x8F91
$delWord  = [string][char]0x5220 + [string][char]0x9664
$old3 = 'i.jsx(He,{title:"' + $editWord + '",children:i.jsx(_e,{size:"small",onClick:()=>F(k),children:i.jsx(ho,{fontSize:"small"})})}),i.jsx(He,{title:"' + $delWord + '",children:i.jsx(_e,{size:"small",color:"error",onClick:()=>void B(k),children:i.jsx(vr,{fontSize:"small"})})})'
$c3 = Count-Match $c $old3
Write-Report "[3] edit-delete pair (F(k)/B(k)) matches: $c3"
if ($c3 -ne 1) {
  # Fallback: locate the edit/delete buttons on tasks page via anchor F(k) and B(k)
  $fkPos = $c.IndexOf('=>F(k),children:i.jsx(ho,{fontSize:"small"})})')
  if ($fkPos -lt 0) { $fkPos = $c.IndexOf('=>F(k)') }
  Write-Report "    F(k) pos: $fkPos"
  $bkPos = $c.IndexOf('=>void B(k),children:i.jsx(vr,{fontSize:"small"})})')
  Write-Report "    B(k) pos: $bkPos"
  throw "patch3 failed: $c3"
}
# Build CJK messages via codepoints
$pauseTitleTail = [string][char]0xFF08 + [string][char]0x5BA2 + [string][char]0x6237 + [string][char]0x7AEF + [string][char]0x8DD1 + [string][char]0x5B8C + [string][char]0x5F53 + [string][char]0x524D + "task" + [string][char]0x540E + [string][char]0x4E0D + [string][char]0x518D + [string][char]0x63A5 + [string][char]0x6536 + [string][char]0xFF09
$resumeTitleTail = [string][char]0xFF08 + [string][char]0x7EE7 + [string][char]0x7EED + [string][char]0x5206 + [string][char]0x53D1 + [string][char]0x4EFB + [string][char]0x52A1 + [string][char]0xFF09
$resumeWord = [string][char]0x6062 + [string][char]0x590D
$pauseConfirm = [string][char]0x786E + [string][char]0x5B9A + $pauseWord + [string][char]0x4EFB + [string][char]0x52A1 + [string][char]0x300C + "`${k.task_name}" + [string][char]0x300D + [string][char]0xFF1F + [string][char]0x5BA2 + [string][char]0x6237 + [string][char]0x7AEF + [string][char]0x5C06 + [string][char]0x8DD1 + [string][char]0x5B8C + [string][char]0x5F53 + [string][char]0x524D + "task" + [string][char]0xFF0C + [string][char]0x4E4B + [string][char]0x540E + [string][char]0x4E0D + [string][char]0x518D + [string][char]0x63A5 + [string][char]0x6536 + [string][char]0x65B0 + "task."
$pausedMsg  = [string][char]0x4EFB + [string][char]0x52A1 + [string][char]0x5DF2 + $pauseWord
$resumedMsg = [string][char]0x4EFB + [string][char]0x52A1 + [string][char]0x5DF2 + $resumeWord + [string][char]0x542F + [string][char]0x7528
$insert = 'k.status===1?i.jsx(He,{title:"' + $pauseWord + $pauseTitleTail + '",children:i.jsx(_e,{size:"small",color:"warning",onClick:()=>void Np(k),children:i.jsx(oe,{variant:"body2",fontWeight:700,fontSize:"small",children:"II"})})}):k.status===2?i.jsx(He,{title:"' + $resumeWord + $resumeTitleTail + '",children:i.jsx(_e,{size:"small",color:"success",onClick:()=>void Rp(k),children:i.jsx(oe,{variant:"body2",fontWeight:700,fontSize:"small",children:"|>"})})}):null,'
$ed = $old3.IndexOf('}),i.jsx(He,{title:"删除"')
$editPart = $old3.Substring(0, $ed + 2)
$delPart  = $old3.Substring($ed + 2)
$new3 = $editPart + $insert + $delPart
$c = $c.Replace($old3, $new3)
Write-Report "[3] applied"

# ============== 4. zr Task API add pause/resume =========================
$old4 = 'remove:e=>Ce(`/admin/tasks/${e}`,{method:"DELETE"}),bind:(e,t)=>Ce(`/admin/tasks/${e}/bind`'
$c4 = Count-Match $c $old4
Write-Report "[4] zr API remove/bind matches: $c4"
if ($c4 -ne 1) { throw "patch4 failed: $c4" }
$new4 = 'remove:e=>Ce(`/admin/tasks/${e}`,{method:"DELETE"}),pause:e=>Ce(`/admin/tasks/${e}/pause`,{method:"POST"}),resume:e=>Ce(`/admin/tasks/${e}/resume`,{method:"POST"}),bind:(e,t)=>Ce(`/admin/tasks/${e}/bind`'
$c = $c.Replace($old4, $new4)
Write-Report "[4] applied"

# ============== 5. Inject Np / Rp handlers before ";return" =============
$mgmtLabel = [string][char]0x4EFB + [string][char]0x52A1 + [string][char]0x7BA1 + [string][char]0x7406
$anchor5 = '}catch(W){t(Oe(W))}};return i.jsxs(ye,{children:[i.jsxs(ye,{sx:{display:"flex",alignItems:"center",gap:1.5,mb:2,flexWrap:"wrap"},children:[i.jsxs(oe,{variant:"h6",sx:{mr:"auto",fontWeight:600},children:["' + $mgmtLabel + '"'
$c5 = Count-Match $c $anchor5
Write-Report "[5] inject-before-return anchor matches: $c5"
if ($c5 -ne 1) {
  # Fallback: search unbind handler ending more broadly
  Write-Report "    anchor sample (first 120): $($anchor5.Substring(0,[Math]::Min(120,$anchor5.Length)))"
  # Try alternate without leading catch's variable name
  $alt5 = '};return i.jsxs(ye,{children:[i.jsxs(ye,{sx:{display:"flex",alignItems:"center",gap:1.5,mb:2,flexWrap:"wrap"},children:[i.jsxs(oe,{variant:"h6",sx:{mr:"auto",fontWeight:600},children:["' + $mgmtLabel + '"'
  $c5alt = Count-Match $c $alt5
  Write-Report "    alt anchor matches: $c5alt"
  if ($c5alt -ge 1) {
    # Use alt but also include preceding catch: prepend catch part
    $altStart = $c.IndexOf($alt5)
    # Look backwards to find the previous `}catch(` or `t(Oe(W))}}`
    $catchPos = $c.LastIndexOf('t(Oe(W))}};', $altStart)
    if ($catchPos -ge 0) {
      $realAnchor = $c.Substring($catchPos, ($altStart - $catchPos) + $alt5.Length)
      Write-Report "    real anchor len=$($realAnchor.Length) matches=$(Count-Match $c $realAnchor)"
      if ((Count-Match $c $realAnchor) -eq 1) { $anchor5 = $realAnchor; $c5 = 1 }
    }
  }
  if ($c5 -ne 1) { throw "patch5 failed uniqueness (c5=$c5)" }
}
# Build inject
$inject5 = '},Np=async k=>{if(window.confirm(`' + $pauseConfirm + '`))try{const W=await zr.pause(k.task_id);if(W.code!=="SUCCESS")return t(W.message);e("' + $pausedMsg + '"),z()}catch(W){t(Oe(W))}},Rp=async k=>{try{const W=await zr.resume(k.task_id);if(W.code!=="SUCCESS")return t(W.message);e("' + $resumedMsg + '"),z()}catch(W){t(Oe(W))}}' + $anchor5.Substring($anchor5.IndexOf(';return'))
# $anchor5 starts with `}catch(W){...}};return i.jsxs...`. We want to REPLACE the whole anchor:
# Old: `...}};return i.jsxs...`
# New: `...}},Np=...,Rp=...;return i.jsxs...`
# So: take anchor up to };return, append our handler defs, then append the rest from ;return onward
$semiPos = $anchor5.IndexOf(';return')
$before = $anchor5.Substring(0, $semiPos)   # }catch(W){t(Oe(W))}}
$after  = $anchor5.Substring($semiPos)      # ;return i.jsxs...
$new5 = $before + ',Np=async k=>{if(window.confirm(`' + $pauseConfirm + '`))try{const W=await zr.pause(k.task_id);if(W.code!=="SUCCESS")return t(W.message);e("' + $pausedMsg + '"),z()}catch(W){t(Oe(W))}},Rp=async k=>{try{const W=await zr.resume(k.task_id);if(W.code!=="SUCCESS")return t(W.message);e("' + $resumedMsg + '"),z()}catch(W){t(Oe(W))}}' + $after
$c = $c.Replace($anchor5, $new5)
Write-Report "[5] applied"

# ============== Write back ==============================================
[IO.File]::WriteAllText($f, $c, $UTF8)
Write-Report "SUCCESS: all 5 patches applied. Backup: $bak"
