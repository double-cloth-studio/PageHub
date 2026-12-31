import assert from "node:assert/strict";
import test from "node:test";
import { readFile } from "node:fs/promises";
import { createServer } from "vite";

test("配置文件使用字段白名单，兼容全局、局部和八类应用模板", async t => {
  const vite = await createServer({
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    optimizeDeps: { noDiscovery: true },
  });
  t.after(() => vite.close());
  const { parseSettings, mergeSettings, templateOf, catalogTemplate, emptyFile, imagePaths, settingsFilename } =
    await vite.ssrLoadModule("/src/features/admin/settings-file.ts");
  assert.equal(settingsFilename(), "pagehub-settings.json");
  assert.equal(settingsFilename("my-app"), "pagehub-my-app.json");
  const { initialForm } = await vite.ssrLoadModule("/src/features/admin/registration-form.ts");
  const { defaultPresentation, imagePrefix } = await vite.ssrLoadModule("/src/models/presentation.ts");
  const profile = defaultPresentation.profile;
  const item = (id, displayOrder) => ({id, appId:id, displayOrder, titleOverride:"", displayEnabled:true, keywords:[]});
  const projects = ["one","two","three"].map(item);
  const apps = projects.map(p => ({ id:p.id, name:p.id, path:"/"+p.id+"/", kind:"static", displayReady:true, startup:"always", actions:[] }));
  const current = { ...defaultPresentation, revision:19, projects };
  const all = { ...emptyFile(), profile, projects, social:{enabled:false}, applications:apps.map(catalogTemplate) };
  const read = data => parseSettings(JSON.stringify(data));
  const example = parseSettings(await readFile(new URL("../../config/settings.example.json",import.meta.url),"utf8"));
  assert.equal(example.profile.signature, profile.signature);
  assert.equal(example.applications[0].staticDir,"dist");
  const guide = example.applications[1];
  assert.equal(guide.github.directory, "dist");
  const remote = catalogTemplate({ ...guide, kind: "static", template: {}, github: {
    ...guide.github, revision: "f".repeat(40), sha256: "a".repeat(64),
  }});
  assert.deepEqual(remote.github, guide.github);
  assert.deepEqual(read({ ...emptyFile(), applications: [remote] }).applications[0].github, guide.github);
  for (const change of [{repository:"https://a:token@github.com/o/p"}, {token:"invalid"}, {directory:"../static"},
    {revision:"already-approved"}, {kind:"release"}, {kind:"ghcr",ref:"latest"}])
    assert.throws(() => read({ ...emptyFile(), applications: [{...guide, github: {...guide.github,...change}}] }));
  const snapshot = read(all);
  assert.equal(mergeSettings(current,apps,snapshot,["profile","projects"],true).changed,false);
  const partial = read({...emptyFile(), projects:[projects[2],projects[0]]});
  const plan = mergeSettings(current,apps,partial,["projects"],false);
  assert.deepEqual(plan.next.projects.map(p=>p.id),["three","two","one"]);
  assert.deepEqual(plan.next.projects.map(p=>p.displayOrder),[0,1,2]);
  assert.deepEqual(current.projects.map(p=>p.id),["one","two","three"]);
  assert.equal(plan.next.revision,19);
  assert.equal(mergeSettings(current,apps,partial,["projects"],true).next.projects.length,2);
  const missing = mergeSettings(current,apps,read({...emptyFile(), projects:[item("missing",0)]}),["projects"],true);
  assert.equal(missing.changed,false);
  assert.deepEqual(missing.skipped,["missing"]);
  const disabled = mergeSettings(current,[{...apps[0], displayReady:false}],partial,["projects"],true);
  assert.equal(disabled.changed,false);
  const image = imagePrefix + "avatar-" + "a".repeat(64)+".png";
  const custom = read({...emptyFile(),profile:{...profile,avatarPath:image}, images:{[image]:"iVBORw0KGgo="}});
  assert.deepEqual(imagePaths(custom),[image]);
  const backgroundPath = imagePrefix + "background-" + "b".repeat(64) + ".png";
  const backgroundPaths = [backgroundPath, imagePrefix + "background-" + "c".repeat(64) + ".png"];
  const landscape = read({...emptyFile(),profile:{...profile,backgroundPaths},images:{[backgroundPath]:"iVBORw0KGgo="}});
  assert.deepEqual(imagePaths(landscape),backgroundPaths);
  const edited = mergeSettings(current,apps,landscape,["profile"],false);
  assert.equal(edited.changed,true);
  assert.deepEqual(edited.changes,["更新首页背景图集"]);
  assert.deepEqual(mergeSettings(edited.next,apps,all,["profile"],false).next.profile.backgroundPaths,[]);
  const old = read({...all,profile:{...profile,backgroundPaths:undefined}});
  assert.equal(mergeSettings(edited.next,apps,old,["profile"],false).changed,false);
  for (const data of [
    {...all,profile:{...profile,backgroundPaths:[image]}}, {...all,profile:{...profile,avatarPath:backgroundPath}},
    {...all,profile:{...profile,backgroundPaths:["https://example.org/image.png"]}},
    {...all,profile:{...profile,backgroundPaths:["/assets/../x.png"]}},
    {...all,profile:{...profile,backgroundPaths:["/assets/"]}},
    {...all,profile:{...profile,backgroundPaths:[backgroundPath,backgroundPath]}},
    {...all,profile:{...profile,backgroundPaths:Array.from({length:9},(_,i)=>`/assets/${i}.png`)}},
    {...all,version:2}, {...all,token:"bad"}, {...all,profile:{...profile,avatarPath:"/assets/../admin/x"}},
    {...all,profile:{...profile,githubUrl:"javascript:alert(1)"}}, {...all,social:{enabled:"false"}},
    {...all,images:{unused:"iVBORw0KGgo="}}, {...all,projects:[projects[0],projects[0]]},
    {...all,projects:[{...projects[0],keywords:Array(21).fill("x")}]},
    {...all,applications:[{...all.applications[0],archive:"temporary"}]},
    {...all,applications:[{...all.applications[0],type:"toString"}]},
    {...all,applications:[{...all.applications[0],upstream:"http://admin:secret@app"}]},
    {...all,applications:[{...all.applications[0],actions:["uninstall"]}]},
  ]) assert.throws(() => read(data));
  assert.throws(()=>parseSettings("!"));
  assert.throws(()=>parseSettings(" ".repeat(16*1024*1024+1)));
  for (const type of ["node","compose","image","static","external","external-compose","managed-static","managed-compose"]) {
    const f = {...initialForm(type),id:"my-app",name:"站点",script:"start:prod",port:"8081",yaml:"secret-field",upload:{token:"secret-field"},
      directory:"/secret-field",upstream:"http://user:secret-field@site", environment:"secret-field", password:"secret-field" };
    const template = templateOf(f,true);
    assert.ok(!JSON.stringify(template).includes("secret-field"));
    assert.equal(read({...emptyFile(),applications:[template]}).applications[0].type,type);
    if (type === "node") assert.equal(template.script,"start:prod");
  }
  const app = catalogTemplate({...apps[0],kind:"compose", template:{port:"8070",health:"/ping",webService:"gateway"}});
  assert.equal(app.port,"8070");
  assert.equal(app.webService,"gateway");
  assert.equal(app.health,"/ping");
});
