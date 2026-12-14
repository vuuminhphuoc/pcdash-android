# Files of the optional CPU temperature helper, each pinned by SHA-256.
# download_lhm.ps1 fetches every package from NuGet, checks the package hash, extracts Entry and checks
# DllSha256. install-cputemp-task.ps1 checks DllSha256 again before copying into Program Files.
#
# LibreHardwareMonitorLib 0.9.6 reads CPU sensors through the PawnIO driver (installed separately, see
# install-cputemp-task.ps1). It no longer carries the WinRing0 driver that Windows Defender flags as
# VulnerableDriver:WinNT/Winring0. LibreHardwareMonitorLib is built for x64 only, so the helper is x64 too.
# System.Management comes with .NET Framework and is not listed.
@{
    Packages = @(
        @{ Id = 'LibreHardwareMonitorLib'; Version = '0.9.6'; PackageSha256 = '60DB5E0D9135F4658B385CAE139D3B9EAEAC0A8E867D322D20B5DBE4C4039197'
           Entry = 'runtimes/win-x64/lib/net472/LibreHardwareMonitorLib.dll'; DllSha256 = '6EBC194316536BA61AF5BE24508AD9FCBB2ECC685E716C12E787C79530F66BF0' }
        @{ Id = 'DiskInfoToolkit'; Version = '1.1.2'; PackageSha256 = 'A997F0B3701E20B2AB9296E07EE4F74F877E75015277FB6BD314ADE1E2C4DB13'
           Entry = 'lib/net472/DiskInfoToolkit.dll'; DllSha256 = '1ACBF51B3C10C51C986CF43021680D34A2E38D9A5BA652BCFA9A1B5F7FC09800' }
        @{ Id = 'RAMSPDToolkit-NDD'; Version = '1.4.2'; PackageSha256 = '57C893824A68C71538055F242586616D4205A671C300897C21B2A6F88270CE64'
           Entry = 'lib/net472/RAMSPDToolkit-NDD.dll'; DllSha256 = 'B6882354C7C8EC186617E421507743DBFAE09C5C1FC24CEF76A1D0C0C26651DE' }
        @{ Id = 'BlackSharp.Core'; Version = '1.0.7'; PackageSha256 = '4F713FE18EE7C85A7C49F28309ADAA815714333326AA81FD4D4A81619ECAA0AB'
           Entry = 'lib/net472/BlackSharp.Core.dll'; DllSha256 = 'CAFB93AFCC8D8A367E21F619673D05C06887D8964867FED1371F02DED1CD3E23' }
        @{ Id = 'HidSharp'; Version = '2.6.4'; PackageSha256 = 'CF55D4B4D7B42DC1D8496B7B592BA00D1ECD48A70BC07BD8DABD3E9976D108E7'
           Entry = 'lib/netstandard2.0/HidSharp.dll'; DllSha256 = '79F2BC8DDFF102E6DBEDE84B2C211A3AEA2ED675BF762FA0F02ECB65F61EE812' }
        @{ Id = 'System.Memory'; Version = '4.6.3'; PackageSha256 = '26078AEB758C9AE985E8BF851F973026061DA6A5EB4837204D0C2D2204C72955'
           Entry = 'lib/net462/System.Memory.dll'; DllSha256 = 'D5E8E4866F9CFA66F7765660F84B210198893E55335487AFE5EBDA342C0E913D' }
        @{ Id = 'System.Buffers'; Version = '4.6.1'; PackageSha256 = 'B00451E91D016FBEC091AD1E361F3A7015E1D91D4047F7E48A74455B2A673D79'
           Entry = 'lib/net462/System.Buffers.dll'; DllSha256 = '2D78D770C9CB997199154AE8C018B9F1D1EFBC86729F7264DDE6DBAD2A12CAC3' }
        @{ Id = 'System.Numerics.Vectors'; Version = '4.6.1'; PackageSha256 = '2BC500A86DCB02F2032D6D877F9E2D6E9E4A79080E57239B4198679D4031F2C7'
           Entry = 'lib/net462/System.Numerics.Vectors.dll'; DllSha256 = '20C2FA81B8C70D651099D762954F285FD4F942E63B2D7217C145DAB8D4B2F4C9' }
        @{ Id = 'System.Runtime.CompilerServices.Unsafe'; Version = '6.1.2'; PackageSha256 = '5F6A7F53AF3465F92BEB6DA873EBE0E496206C313313B98BADEE4355A6B25937'
           Entry = 'lib/net462/System.Runtime.CompilerServices.Unsafe.dll'; DllSha256 = '08CBD7278B66F1E68425A82D4B97181A4130D93E3DD91831407ABA7212CCDACF' }
        @{ Id = 'System.Threading.AccessControl'; Version = '10.0.3'; PackageSha256 = '9F4F28238E13C6CC47B789A4A1D5647997747594DFCFD45C1526F9B671CDE073'
           Entry = 'lib/net462/System.Threading.AccessControl.dll'; DllSha256 = '5E3A3902F04F840C0FC1F9C2F249F804F6CFDF7901B2E06778BC2A4603AE4694' }
        @{ Id = 'System.Security.AccessControl'; Version = '6.0.0'; PackageSha256 = 'A8EC961016CDAF7123C92F9EB451BCFF331BB8F8C0F8EF9D8BBD7B24FF42C728'
           Entry = 'lib/net461/System.Security.AccessControl.dll'; DllSha256 = 'FF14C5F628B9A6798D173AEFBBA0A43D61E66F715108E2576AC0D3DFAB9071D0' }
        @{ Id = 'System.Security.Principal.Windows'; Version = '5.0.0'; PackageSha256 = '081390C25F6F78592B28ADA853C24514488A221FE9F9A24EFAAF5373643FF3D6'
           Entry = 'lib/net461/System.Security.Principal.Windows.dll'; DllSha256 = 'B4D8E15ADC235D0E858E39B5133E5D00A4BAA8C94F4F39E3B5E791B0F9C0C806' }
    )
}
