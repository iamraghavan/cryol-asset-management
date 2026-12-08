using Cryol.Installation;

if (args.Length != 2) throw new Exception("Expected payload and isolated test directory.");
var payload=Path.GetFullPath(args[0]);
var root=Path.GetFullPath(args[1]);
var manifest=Packages.Verify(payload);
if(manifest.Platform!=Preflight.Platform)throw new Exception("Test payload architecture mismatch.");
var config=new SetupConfig { Profile="enterprise", Components=manifest.Components, Directory=root, PublicUrl="https://localhost:18443", Hostname="localhost", Port=18443, Offline=true, PackageDirectory=payload, AcceptLicense=true, AutoStart=false, DesktopShortcut=false, StartMenuShortcut=false, OrganizationName="Enterprise validation" };
config.Validate();
// CI validates the real service stack on a constrained runner. Production setup
// still applies its administrator, 16 GiB RAM and disk-space preflight checks.
await ContainerProvisioner.Apply(config,payload,new Recorder(),CancellationToken.None);
using var client=Certificates.Client(Path.Combine(root,"data/tls/ca.pem"));
for(var i=0;i<90;i++) {
 try {using var response=await client.GetAsync(config.PublicUrl+"/api/v1/system/readiness");if(response.IsSuccessStatusCode){Console.WriteLine("PASS: enterprise stack readiness with installation CA verification.");return 0;}}catch(HttpRequestException){}
 await Task.Delay(2000);
}
throw new Exception("Enterprise readiness timed out.");
internal sealed class Recorder:IProgress<ProgressEvent>{public void Report(ProgressEvent value)=>Console.WriteLine(value.Phase+": "+value.Message);}
