import type {IUniform, Vector3, WebGLProgramParametersWithUniforms} from 'three'
import {GRID_METERS} from '../../algorithm-viz/src/defaults'

// =============== 制造台顶盖 ===============
// 根据 00:59.91 顶盖和滑块的原始模型尺寸，在面板局部坐标补足螺孔与压缝。
// 只在近景增强材质中计算。按像素足迹滤掉不足一像素的孔，避免斜视时闪动。
const assemblyFinish = `
      vec2 sheet=vec2(abs(bpPanel.x),bpPanel.y);
      vec2 px=max(fwidth(bpPanel),vec2(.002));
      float pixel=max(px.x,px.y);
      float sharp=1.-smoothstep(.021,.061,pixel);
      if(sharp>0.&&bpLocal.w>4.21){
        float level=bpLocal.w;
        vec2 spot=vec2(1.);
        float bevel=1.;
        if(abs(level-4.552)<.004){
          vec2 edge=vec2(.37,.4385)-abs(sheet-vec2(1.48,-1.1355));
          spot=edge-.047;
          bevel=min(edge.x,edge.y);
        }else if(abs(level-4.452)<.004){
          vec2 edge=vec2(.32,1.123)-abs(sheet-vec2(1.48,.426));
          spot=vec2(edge.x-.052,min(abs(sheet.y-.76),abs(sheet.y-1.489)));
          bevel=min(edge.x,edge.y);
        }else if(abs(level-4.606)<.004){
          vec2 edge=vec2(.46,.5185)-abs(sheet-vec2(0.,-.0395));
          spot=vec2(edge.x-.05,min(abs(sheet.y-.283),abs(sheet.y+.447)));
          bevel=min(edge.x,sheet.y+.558);
        }else if(abs(level-4.372)<.004&&sheet.x<1.02){
          spot=vec2(sheet.x-.947,abs(sheet.y)-.35);
          float slot=max(abs(sheet.x-.781)*.82,abs(abs(sheet.y)-.286)*3.86);
          diffuseColor.rgb*=1.-.87*sharp*(1.-smoothstep(.044,.067+pixel,slot));
          bevel=min(1.01-sheet.x,.41-abs(sheet.y));
        }else if(abs(level-4.267)<.004){
          float trim=min(min(1.3-sheet.x,1.04-abs(sheet.y)),1.206-.61*sheet.x-.778*sheet.y);
          diffuseColor.rgb*=vec3(1.6,1.38,1.20);
          bevel=abs(trim-.078);
          spot=vec2(sheet.x-.626,abs(sheet.y)-.926);
        }
        float hole=1.-smoothstep(.007,.018+.44*pixel,length(spot));
        float gloss=1.-smoothstep(.006,.013+.43*pixel,length(spot-vec2(.006,.021)));
        float lip=1.-smoothstep(.001,.009+.33*pixel,abs(bevel-.009));
        diffuseColor.rgb*=1.-sharp*(.73*hole+.27*lip);
        diffuseColor.rgb+=sharp*gloss*.14;
      }`

// =============== 建筑近景光照 ===============
// 不给每栋建筑加光源。以实例底部为切平面，按每个片元到地面施工灯的水平距离衰减，
// 让绕拍、跨纬线、堆叠和机构运动共用同一光源。正交远景图集仍使用其自身的照明。
export function workLight(
  shader: WebGLProgramParametersWithUniforms,
  lamp: IUniform<Vector3>,
  night: IUniform<number>,
  assembly: boolean,
  detail: boolean,
  surface: boolean,
): void {
  shader.uniforms.bpLamp = lamp
  shader.uniforms.bpNight = night
  const cap = assembly && detail
  const attributes = 'varying vec4 bpLocal;varying vec4 bpUp;\n' + (cap ? 'varying vec2 bpPanel;\n' : '')
  const cavity = detail ? 'varying float bpCavity;\n' : ''
  shader.vertexShader =
    (detail ? 'attribute float cavity;\n' + cavity : '') +
    'uniform vec3 bpLamp;\n' +
    attributes +
    shader.vertexShader.replace(
      '#include <project_vertex>',
      `
    #include <project_vertex>
    ${detail ? 'bpCavity=cavity;' : ''}
    ${cap ? 'bpPanel=position.xz*' + GRID_METERS + ';' : ''}
    bpLocal=vec4(0.);
    bpUp=vec4(0.,1.,0.,0.);
    #ifdef USE_INSTANCING
      if(!isOrthographic){
        vec3 base=(modelMatrix*instanceMatrix[3]).xyz;
        vec3 up=normalize(base);
        vec3 obj=(modelMatrix*instanceMatrix*vec4(transformed,1.)).xyz;
        vec3 delta=bpLamp-obj;
        delta-=up*dot(delta,up);
        bpLocal=vec4(mat3(viewMatrix)*delta,position.y*${GRID_METERS});
        bpUp=vec4(mat3(viewMatrix)*up,1.-smoothstep(78.,175.,distance(cameraPosition,bpLamp)));
      }
    #endif`,
    )
  shader.fragmentShader = 'uniform float bpNight;\n' + cavity + attributes + shader.fragmentShader
  if (surface) {
    // 盒子的金属度和粗糙度共用一张纹理，只取样一次。为没有环境立方图的施工视图保留漫反射。
    shader.fragmentShader = shader.fragmentShader
      .replace(
        '#include <roughnessmap_fragment>',
        `
        vec2 finishMap=texture2D(roughnessMap,vRoughnessMapUv).gb;
        float roughnessFactor=.208+.665*finishMap.x;`,
      )
      .replace('#include <metalnessmap_fragment>', 'float metalnessFactor=.055+.47*finishMap.y;')
  }
  if (assembly) {
    // Mk.III 的舱底及上滑台是独立水平面。只在这两个高度压低内衬反光，保留贴图上的铆钉与端盖。
    shader.fragmentShader = shader.fragmentShader.replace(
      '#include <map_fragment>',
      `
      #include <map_fragment>
      float coating=smoothstep(.10,.28,diffuseColor.b-diffuseColor.r)*bpNight;
      diffuseColor.rgb*=mix(vec3(1.),vec3(.17,.87,.89),coating);
      float bed=min(abs(bpLocal.w-4.267),abs(bpLocal.w-1.131));
      if(bed<.006) diffuseColor.rgb*=vec3(.139,.188,.512);
      ${cap ? assemblyFinish : ''}`,
    )
  }
  shader.fragmentShader = shader.fragmentShader.replace(
    '#include <opaque_fragment>',
    `
    if(bpUp.w>0.){
      vec3 up=bpUp.xyz;
      vec3 eye=normalize(vViewPosition);
      float facing=clamp(dot(up,normal),-1.,1.);
      float r2=dot(bpLocal.xyz,bpLocal.xyz);
      float pool=exp(-r2*.0108);
      vec3 localSun=normalize(bpLocal.xyz+up*6.);
      float lambert=max(0.,dot(localSun,normal));
      float ambient=.66+.29*facing;
      vec3 tint=vec3(.82,.666,.334)*pool;
      vec3 cool=vec3(.022,.035,.117)*ambient;
      vec3 light=cool+tint*(.41*ambient+.57*lambert);
      vec3 surfaceColor=diffuseColor.rgb;
      vec3 direct=outgoingLight-totalEmissiveRadiance;
      vec3 reflected=surfaceColor*light*(1.-.48*metalnessFactor);
      reflected+=direct*(.009+.10*pool);
      ${
        detail
          ? `
      float polished=1.-roughnessFactor;
      vec3 ray=reflect(-eye,normal);
      float horizon=dot(ray,up);
      float rim=pow(1.-min(1.,abs(dot(eye,normal))),3.);
      float band=1.-smoothstep(.015,.37,abs(horizon-.115));
      vec3 spec=mix(vec3(.045),surfaceColor,metalnessFactor);
      vec3 sky=vec3(.36,.58,1.)*(.153+.28*max(0.,horizon)+.47*band);
      vec3 edge=sky*(spec+vec3(.26*rim))*(.19+polished);
      float glint=pow(max(0.,dot(localSun,ray)),9.+83.*polished);
      reflected+=tint*spec*glint*(.14+polished*2.);
      reflected+=edge*(.31+.26*pool);
      direct+=edge*.76;
      float ao=1.-.73*bpCavity;
      reflected*=ao;
      direct*=1.-.62*bpCavity;
      reflected*=.699+.301*smoothstep(.004,.269,bpLocal.w);`
          : ''
      }
      outgoingLight=mix(outgoingLight,totalEmissiveRadiance+mix(direct,reflected,bpNight),bpUp.w);
    }
    #include <opaque_fragment>`,
  )
}
