"""Independent offline oracle for well-formed synthetic transfer vectors."""
import base64,hashlib,urllib.parse

def b64(b):return base64.b64encode(b).decode("ascii")
def digest(b):return hashlib.sha256(b).hexdigest()
def ext(lang,name):return f"UTF-8'{lang}'"+urllib.parse.quote(name,safe="!#$&+-.^_`|~")
def url(media,b):return f"data:{media};base64,{b64(b)}"
def manifest(entries):return "".join(h+(" *" if binary else "  ")+name+"\n" for h,binary,name in entries)

def make(name,b,entries=None,media="application/octet-stream",lang="ru",expected_name=None,expected_media=None):
    if entries is None:entries=[(digest(b),True,name)]
    return dict(display_name_ext_value=ext(lang,name),payload_data_url=url(media,b),sha256_manifest=manifest(entries),expected_display_name=name if expected_name is None else expected_name,expected_media_type=media if expected_media is None else expected_media)

def oracle(x):
    charset,lang,wire=x["display_name_ext_value"].split("'",2)
    assert charset=="UTF-8"
    name=urllib.parse.unquote(wire,encoding="utf-8",errors="strict")
    head,wire=x["payload_data_url"].split(",",1)
    assert head.startswith("data:") and head.endswith(";base64")
    media=head[5:-7]
    raw=base64.b64decode(wire,validate=True)
    sha=hashlib.sha256(raw)
    hx=sha.hexdigest()
    entries=[(line[:64],line[65]=="*",line[66:]) for line in x["sha256_manifest"].split("\n")[:-1]]
    # Only exact literal label equality has authority here: no path operations.
    name_rows=[i for i in entries if i[2]==name]
    digest_rows=[i for i in name_rows if i[0]==hx]
    binary_rows=[i for i in digest_rows if i[1]]
    nr=ext(lang,name)==x["display_name_ext_value"]
    dr=url(media,raw)==x["payload_data_url"]
    mr=manifest(entries)==x["sha256_manifest"]
    canonical=nr and dr and mr
    expected_name=name==x["expected_display_name"]
    expected_media=media==x["expected_media_type"]
    consistent=canonical and expected_name and expected_media and len(name_rows)==1 and len(binary_rows)==1
    return dict(decision="consistent" if consistent else "review",display_name=name,language=lang,media_type=media,digest=dict(bytes=len(raw),sha256=hx,sha256_base64=b64(sha.digest())),name_matches_expected=expected_name,media_matches_expected=expected_media,manifest_name_count=len(name_rows),manifest_digest_count=len(digest_rows),manifest_binary_count=len(binary_rows),name_roundtrip=nr,payload_roundtrip=dr,manifest_roundtrip=mr,canonical_wires=canonical,consistent=consistent)
