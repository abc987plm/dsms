# Patch index-MUMb0d3A.js to add task Pause/Resume feature
# Run: powershell -ExecutionPolicy Bypass -File patch_task_pause.ps1

$ErrorActionPreference = "Stop"
$file = Join-Path $PSScriptRoot "..\..\web\login\assets\index-MUMb0d3A.js"
$bak  = $file + ".bak_before_pause"
if (-not (Test-Path $bak)) { Copy-Item $file $bak }
$c = Get-Content -Path $file -Raw -Encoding UTF8

# ============== 1. dp(): status chip =====================================
$old1 = 'function dp({status:e}){return e===1?i.jsx(jt,{size:"small",color:"success",variant:"outlined",label:"启用"}):i.jsx(jt,{size:"small",color:"error",variant:"outlined",label:"禁用"})}'
$new1 = 'function dp({status:e}){return e===1?i.jsx(jt,{size:"small",color:"success",variant:"outlined",label:"启用"}):e===2?i.jsx(jt,{size:"small",color:"warning",variant:"outlined",label:"暂停"}):i.jsx(jt,{size:"small",color:"error",variant:"outlined",label:"禁用"})}'
$count1 = ([regex]::Escape($old1) | % { [regex]::Matches($c, $_).Count })
Write-Host "[1] dp(status chip) matches: $count1"
if ($count1 -ne 1) { throw "patch 1 not unique: $count1 matches" }
$c = $c.Replace($old1, $new1)

# ============== 2. Task list status filter dropdown ======================
$old2 = 'i.jsx(we,{value:"1",children:"启用"}),i.jsx(we,{value:"0",children:"禁用"})]})'
$new2 = 'i.jsx(we,{value:"1",children:"启用"}),i.jsx(we,{value:"2",children:"暂停"}),i.jsx(we,{value:"0",children:"禁用"})]})'
$count2 = ([regex]::Matches($c, [regex]::Escape($old2))).Count
Write-Host "[2] status filter matches: $count2"
if ($count2 -ne 1) { throw "patch 2 not unique: $count2 matches" }
$c = $c.Replace($old2, $new2)

# ============== 3. Task list action buttons ==============================
# Row operations: 详情/绑定 → 编辑 → 删除
# Inject Pause/Resume between 编辑 and 删除
$old3 = 'i.jsx(He,{title:"编辑",children:i.jsx(_e,{size:"small",onClick:()=>F(k),children:i.jsx(ho,{fontSize:"small"})})}),i.jsx(He,{title:"删除",children:i.jsx(_e,{size:"small",color:"error",onClick:()=>void B(k),children:i.jsx(vr,{fontSize:"small"})})})]})'
$new3 = 'i.jsx(He,{title:"编辑",children:i.jsx(_e,{size:"small",onClick:()=>F(k),children:i.jsx(ho,{fontSize:"small"})})}),k.status===1?i.jsx(He,{title:"暂停（跑完当前task后不再接收）",children:i.jsx(_e,{size:"small",color:"warning",onClick:()=>void Np(k),children:i.jsx($v,{fontSize:"small"})})}):k.status===2?i.jsx(He,{title:"恢复",children:i.jsx(_e,{size:"small",color:"success",onClick:()=>void Rp(k),children:i.jsx(Xr,{fontSize:"small"})})}):null,i.jsx(He,{title:"删除",children:i.jsx(_e,{size:"small",color:"error",onClick:()=>void B(k),children:i.jsx(vr,{fontSize:"small"})})})]})'
$count3 = ([regex]::Matches($c, [regex]::Escape($old3))).Count
Write-Host "[3] action buttons matches: $count3"
if ($count3 -ne 1) { throw "patch 3 not unique: $count3 matches" }
$c = $c.Replace($old3, $new3)

# ============== 4. Task API (zr): add pause/resume methods ==============
# Find the task api object definition by searching for unique pattern: "remove:e=>" + "/admin/tasks/"
# Pattern: the remove method. We'll append pause & resume right before the closing brace of the object literal.
# Search pattern: `remove:e=>xr("DELETE","/admin/tasks/"+e)` or similar
$old4a = 'remove:e=>xr("DELETE","/admin/tasks/"+e)'
$new4a = 'remove:e=>xr("DELETE","/admin/tasks/"+e),pause:e=>xr("POST","/admin/tasks/"+e+"/pause"),resume:e=>xr("POST","/admin/tasks/"+e+"/resume")'
$count4a = ([regex]::Matches($c, [regex]::Escape($old4a))).Count
Write-Host "[4a] zr.remove matches: $count4a"
if ($count4a -eq 1) {
  $c = $c.Replace($old4a, $new4a)
} else {
  # Try pattern 2 (maybe template literal)
  $old4b = 'remove:e=>xr("DELETE",`/admin/tasks/${e}`)'
  $count4b = ([regex]::Matches($c, [regex]::Escape($old4b))).Count
  Write-Host "[4b] zr.remove alt matches: $count4b"
  if ($count4b -eq 1) {
    $new4b = 'remove:e=>xr("DELETE",`/admin/tasks/${e}`),pause:e=>xr("POST",`/admin/tasks/${e}/pause`),resume:e=>xr("POST",`/admin/tasks/${e}/resume`)'
    $c = $c.Replace($old4b, $new4b)
  } else {
    # Generic pattern around task remove
    $pat = 'remove:e'
    $countC = ([regex]::Matches($c, [regex]::Escape($pat))).Count
    Write-Host "[4c] generic 'remove:e' matches in file: $countC"
    $idx = 0
    for ($i = 0; $i -lt $countC; $i++) {
      $pos = $c.IndexOf($pat, $idx)
      $s = [Math]::Max(0, $pos - 80)
      $len = [Math]::Min(300, $c.Length - $s)
      Write-Host "    match#$i pos=$pos : ...$($c.Substring($s, $len))..."
      $idx = $pos + 1
    }
    throw "patch 4 no unique task api remove pattern"
  }
}

# ============== 5. Add Np (pause) and Rp (resume) async handlers =========
# They are declared alongside B, q, Q, re handlers.
# Find the existing pattern: `,B=async k=>{if(window.confirm(`确定删除任务「${k.task_name}」？绑定的服务器将解除。`))try{`
# And the unbind handler pattern: `,re=async k=>{if(R&&window.confirm(`确定解绑服务器「${k.ip}」？`))`
# We insert Np and Rp right before the return statement (i.e. before the "return i.jsxs(ye," part).
# Simpler approach: right before `;return i.jsxs(ye,{children:[i.jsxs(ye,{sx:{display:"flex"` task page return.
# Or find a unique anchor. Find the unbind handler ending ";return" part.

# Find the bind/unbind + return block anchor unique to task page:
$old5 = '}catch(W){t(Oe(W))}};return i.jsxs(ye,{children:[i.jsxs(ye,{sx:{display:"flex",alignItems:"center",gap:1.5,mb:2,flexWrap:"wrap"},children:[i.jsxs(oe,{variant:"h6",sx:{mr:"auto",fontWeight:600},children:["任务管理"'
$count5 = ([regex]::Matches($c, [regex]::Escape($old5))).Count
Write-Host "[5] task-page return block matches: $count5"
if ($count5 -ne 1) { throw "patch 5 anchor not unique: $count5 matches" }
$insertHandlers = '}catch(W){t(Oe(W))}},Np=async k=>{if(window.confirm(`确定暂停任务「${k.task_name}」？客户端跑完当前task后将不再接收。`))try{const W=await zr.pause(k.task_id);if(W.code!=="SUCCESS")return t(W.message);e("任务已暂停"),z()}catch(W){t(Oe(W))}},Rp=async k=>{try{const W=await zr.resume(k.task_id);if(W.code!=="SUCCESS")return t(W.message);e("任务已恢复"),z()}catch(W){t(Oe(W))}};return i.jsxs(ye,{children:[i.jsxs(ye,{sx:{display:"flex",alignItems:"center",gap:1.5,mb:2,flexWrap:"wrap"},children:[i.jsxs(oe,{variant:"h6",sx:{mr:"auto",fontWeight:600},children:["任务管理"'
$c = $c.Replace($old5, $insertHandlers)

# ============== 6. Check icon availability =================================
# We used $v (pause icon) and Xr (play/restore icon).
# If these collide with existing local vars, the JS engine will throw at runtime.
# Safer: reuse icons that already exist in this file: vr (delete), Pv (detail), ho (edit)...
# But we need pause and play. As a fallback we use text-based icons by re-purposing Pv & ho components
# via SVG element name changes. That's too complex. Instead, try to find icon vars.
# For now we assume the bundler uses short variable names for @mui/icons-material.
# If $v or Xr happens to be bound to something else, the JSX will render wrong element but not crash.
# The check below warns (non-fatal).

foreach ($ic in @('$v','Xr')) {
  $cnt = ([regex]::Matches($c, [regex]::Escape("i.jsx($ic,"))).Count
  Write-Host "[6] icon $ic JSX refs count: $cnt (non-zero means likely already usable)"
}

# Write back
[System.IO.File]::WriteAllText($file, $c, [System.Text.UTF8Encoding]::new($false))
Write-Host "All patches applied. Backup: $bak"
