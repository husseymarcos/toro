import yaml, json, os
ROOT = os.path.dirname(os.path.abspath(__file__))
while not os.path.exists(os.path.join(ROOT, 'openapi.yaml')) and ROOT != '/':
    ROOT = os.path.dirname(ROOT)
d = yaml.safe_load(open(os.path.join(ROOT, 'openapi.yaml')))
out = {}
def content_examples(content):
    items = []
    for ct, c in content.items():
        if 'example' in c:
            items.append(('', c['example']))
        if 'examples' in c:
            for k, v in c['examples'].items():
                items.append((k, v.get('value')))
    return items
for path, ops in d['paths'].items():
    for method, op in ops.items():
        opid = op.get('operationId', f"{method}_{path}")
        rb = op.get('requestBody', {}).get('content', {})
        for name, ex in content_examples(rb):
            key = f"{opid}_request" + (f"_{name}" if name else "")
            out[key] = ex
        for code, r in op.get('responses', {}).items():
            for name, ex in content_examples(r.get('content', {})):
                key = f"{opid}_response{code}" + (f"_{name}" if name else "")
                out[key] = ex
out['health_up'] = {"status": "ok"}
FIXTURES = os.path.join(ROOT, 'ios/ToroKit/Tests/ToroKitTests/Fixtures')
os.makedirs(FIXTURES, exist_ok=True)
with open(os.path.join(FIXTURES, 'openapi-examples.json'), 'w') as f:
    json.dump(out, f, indent=1, ensure_ascii=False, sort_keys=True)
    f.write('\n')
print(f"{len(out)} fixtures")
for k in sorted(out):
    print(k, type(out[k]).__name__, (len(out[k]) if isinstance(out[k], (list, dict)) else ''))
