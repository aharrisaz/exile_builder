-- Headless stand-ins for the drawing and window functions Path of Building expects.
local callbacks={} ; mainObject=nil
function runCallback(n,...) if callbacks[n] then return callbacks[n](...) elseif mainObject and mainObject[n] then return mainObject[n](mainObject,...) end end
function SetCallback(n,f) callbacks[n]=f end function GetCallback(n) return callbacks[n] end function SetMainObject(o) mainObject=o end
local ih={} ih.__index=ih function NewImageHandle() return setmetatable({},ih) end
function ih:Load() self.valid=true end function ih:Unload() self.valid=false end function ih:IsValid() return self.valid end function ih:SetLoadingPriority() end function ih:ImageSize() return 1,1 end
local function nop() end
for _,n in ipairs{"RenderInit","SetClearColor","SetDrawLayer","SetViewport","SetDrawColor","DrawImage","DrawImageQuad","DrawString","SetWindowTitle","SetCursorPos","ShowCursor","Copy","TakeScreenshot","ConExecute","ConClear","SpawnProcess","OpenURL","SetProfiling","Restart","Exit","SetForeground","SetBlendMode","SetDPIScaleOverridePercent","AbortSubScript","SetWorkDir","RemoveDir","MakeDir","SetDrawSubLayer"} do _G[n]=nop end
function GetDrawLayer() return 0,0 end function GetDPIScaleOverridePercent() return 0 end
function GetScreenSize() return 1920,1080 end function GetVirtualScreenSize() return 1920,1080 end function GetScreenScale() return 1 end function GetDrawColor() return 1,1,1,1 end
function DrawStringWidth(h,f,s) return 1 end function DrawStringCursorIndex() return 0 end
function StripEscapes(t) return (t:gsub("%^%d",""):gsub("%^x%x%x%x%x%x%x","")) end
function GetAsyncCount() return 0 end function GetCursorPos() return 0,0 end function IsKeyDown() end function Paste() end
function Deflate() return "" end function Inflate() return "" end
local t0=os.clock() function GetTime() return (os.clock()-t0)*1000 end
function GetScriptPath() return "." end function GetRuntimePath() return "." end function GetUserPath() return nil end function GetWorkDir() return "." end
function NewFileSearch() return nil end function LaunchSubScript() end function IsSubScriptRunning() end
function LoadModule(f,...) if not f:match("%.lua") then f=f..".lua" end local fn,e=loadfile(f) if fn then return fn(...) else error("LoadModule "..f..": "..e) end end
function PLoadModule(f,...) if not f:match("%.lua") then f=f..".lua" end local fn,e=loadfile(f) if fn then return PCall(fn,...) else error("PLoadModule "..f..": "..e) end end
function PCall(f,...) local r={xpcall(f,debug.traceback and function(m) return debug.traceback(m) end,...)} if r[1] then table.remove(r,1) return nil,unpack(r) else return r[2] end end
VERB=false function ConPrintf(f,...) if VERB then print(string.format(f,...)) end end
function ConPrintTable() end
package.path="./lua/?.lua;./lua/?/init.lua;"..package.path; package.cpath="./?.dll;"..package.cpath
local rq=require function require(n) if n=="lcurl.safe" then return end return rq(n) end
arg={}
local s=io.open("Launch.lua"):read("*a"):gsub("^#@[^\n]*\n","\n") assert(loadstring(s,"@Launch.lua"))()
launch.CheckForUpdate=nop
mainObject=launch
-- Never write settings or builds.
runCallback("OnInit") 
if launch.main then launch.main.SaveSettings=nop end
runCallback("OnFrame")
if launch.promptMsg then print("PROMPT",launch.promptMsg) end
build=launch.main.modes["BUILD"]
function newBuild() launch.main:SetMode("BUILD",false,"t") runCallback("OnFrame") end
function loadXML(x,n) launch.main:SetMode("BUILD",false,n or "t",x) runCallback("OnFrame") end
