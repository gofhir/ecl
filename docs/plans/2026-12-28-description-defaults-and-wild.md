# Descripciones activas por defecto (#48) y barra invertida en `wild` (#49)

Estado: **aprobado por el usuario el 2026-12-28**, con las dos propuestas de la ronda 3; implementado y revisado. Base: `efb8f8d` (v1.7.0).

## 1. Problema, medido

Sonda sobre el proveedor de referencia, con y sin `DescriptionRowMatcher` (mismo resultado). «old» es la única descripción inactiva, en español y miembro de en-GB.

| Expresión | Hoy | Debe dar |
|---|---|---|
| `* {{ D term = "old" }}` | el concepto | vacío |
| `* {{ D language = es }}`, `{{ D language != en }}`, `{{ D id = <old> }}`, `{{ D dialectId = <en-GB> }}` | el concepto | vacío |
| `* {{ D term = "old", active = * }}` | el concepto | el concepto |
| `* {{ D term = wild:"a\\*b" }}` | encuentra `a*b` | encuentra `a\xb`, no `a*b` |
| `* {{ D term = wild:"a\*b" }}` | encuentra `a*b` | igual |

Ninguno da error.

## 2. Estándar y otras implementaciones

ECL, docs.snomed.org, consultado el 2026-12-28:

- §6.8, Active Filter: «By default, only active descriptions are included in the substrate.» El sustrato es aquello sobre lo que se evalúa la expresión, así que el valor por defecto alcanza a todo filtro de descripción, no solo a `term`. El texto no lo dice filtro por filtro.
- §6.8: «either (i.e. active = "*")».
- §6.9: «By default, both active and inactive concepts are included in the substrate.» Los filtros `{{ C … }}` no cambian.
- §5: `escapedWildChar = BS QM / BS BS / BS star`; en `wildSearchTerm`, `\\` es una barra y `\*` un asterisco literal.
- §6.8, Wildcard: `*` es «any (zero to many) characters» y se compara «against the entire candidate description term».

Snowstorm (código leído, no ejecutado): `ECLContentService.applyActiveFilters` exige `active = true` si el bloque no trae filtro `active`, sobre la consulta de descripciones completa, con sus filtros de término, idioma, tipo y dialecto.

## 3. Diseño

### 3.1 Valor por defecto

Un bloque de descripción **sin cláusula `active`** se evalúa como si dijera `active = true`. Cuenta la presencia de la cláusula, no su efecto: `active = *` la tiene y sigue sin restringir. Que cada bloque decida por sí mismo es nuestra lectura; el texto no lo dice.

El cambio está en un solo punto: `filterByDescriptionBlock`, después de su salida para un bloque sin cláusulas de descripción, prepara una copia de ellas antes de elegir camino:

1. Si el proveedor implementa `DescriptionRowMatcher` **o** `DescriptionMetadataProvider`, y ninguna de esas cláusulas es `ActiveFilter`, agrega `ActiveFilter{Value: true}`. Sin ninguna de las dos no agrega nada. Se miran las cláusulas ya clasificadas: en un árbol a mano sin familia, un `ActiveFilter` se lee como del concepto y no quita el valor por defecto de la descripción.
2. Con la misma condición sobre el proveedor, haya o no cláusula `active`, un `TermFilter` con `Terms` vacío y el campo obsoleto `Term` escrito se reemplaza por una copia con ese término en `Terms`, con su `MatchType`. El nodo original no se modifica. Hoy no restringe nada; sin esto, el paso 1 cambiaría su respuesta de vacía a todas las descripciones activas.

El resto del evaluador no cambia. Así la equivalencia con `active = true` se cumple por construcción, también en los bloques solo de dialecto y en los que no restringen nada.

| Proveedor | Comportamiento |
|---|---|
| con `DescriptionRowMatcher` | correcto, por fila |
| solo con `DescriptionMetadataProvider` | correcto, salvo H3: el dialecto y el estado pueden venir de descripciones distintas del concepto |
| sin ninguna de las dos | recibe las mismas llamadas que hoy y responde igual que hoy |

En el tercer caso no se envía `Active`: la declaración existe porque un proveedor anterior puede no combinar ese campo con los demás. Es un límite conocido, que se documenta en el contrato y en el README.

Orden de los errores: el de la expresión con `active = true` escrito. Por ejemplo, si `MatchDescription` falla y además falta el resolvedor de alias de dialecto, ahora se informa lo primero.

Costo: por dimensión, un bloque solo de dialecto hace una llamada más a `MatchDescription`, la misma que hoy hace si se escribe `active = true`.

### 3.2 `wild`

La ambigüedad está en el texto que recibe el proveedor: `a\*b` significa dos cosas. Se agrega un campo de texto sin pérdida:

- `WildPattern string` en `ast.SearchTerm`, `SearchTermOpts` y `DescriptionFilterOpts`. En él `*` es el comodín, `\*` un asterisco y `\\` una barra; la comilla va decodificada. Está vacío si el término no es `wild`.
- `ecl.WildSegments(pattern string) []string` devuelve los textos literales entre comodines, sin escapes: `a\\*b` da `a\` y `b`; `a\*b` da `a*b`. El proveedor no escribe su propio decodificador.
- `Text` y `Term` conservan su contenido actual, salvo los espacios junto a las comillas, que hoy se recortan y la gramática cuenta (`wildSearchTermSet = QM wildSearchTerm QM`). Corrección de la revisión de código, ronda 1.
- **Precedencia:** el evaluador usa `WildPattern` solo si corresponde a `Text`, es decir, si codificado con la regla actual da ese mismo texto. Si no, porque el árbol se armó o se editó a mano, lo deriva de `Text`, con la lectura de hoy. La regla vale también con `Text` vacío. Quien edita un árbol y necesita el caso ambiguo escribe los dos campos, `WildPattern` y el `Text` que le corresponde; editar solo `Text` conserva el significado que ese texto tiene hoy. El proveedor lo recibe siempre en un término `wild`.

| Alternativa | Por qué no |
|---|---|
| un campo `[]string` con los segmentos | los tipos dejarían de ser comparables: rompe a quien los use como clave de un mapa |
| dejar `\\` codificado en `Term` | un proveedor sin actualizar perdería `wild:"a\\b"`, que hoy funciona, sin aviso |
| otra codificación dentro de `Term` | todo texto ya tiene un significado para los proveedores actuales |
| una interfaz de capacidad y rechazar el caso sin ella | más superficie para un caso raro; ignorar el campo no empeora ninguna respuesta |

### 3.3 Compatibilidad

Todo es aditivo, sin versión mayor, y los tipos siguen siendo comparables. Un literal sin nombres de campo (`ast.SearchTerm{"x", "wild"}`) deja de compilar: la promesa de compatibilidad de Go lo excluye de forma expresa («Unkeyed struct literals»), `go vet` lo señala, y la política del repo permite agregar campos (`2026-08-18-ecl-remediation-plan.md`, Restricción central). Se anota en el changelog. El cambio de resultados por defecto va en una versión menor (1.8.0).

## 4. Pruebas

Los valores esperados salen de §2, no de ejecutar el código.

1. **Fixture que distingue:** un concepto cuya única descripción es inactiva, con idioma, tipo, módulo, fecha, id y dialecto que ninguna otra tiene; y otro con una descripción inactiva miembro del dialecto y una activa que no lo es.
2. `semantics_test.go`, por los dos caminos: cada cláusula sobre la descripción inactiva (también negada), sin `active`, con `active = *`, `= false` y `= true`; dos bloques con distinto `active`; un bloque que no restringe nada, solo y junto a `active = *`; `{{ C … }}` sin cambios; H3 fijado como defecto en el camino por dimensión.
3. Proveedor sin declaraciones, y otros solo con `DescriptionIDProvider` o `NegatingDescriptionProvider`: llamadas, respuestas y rechazos idénticos a los de v1.7.0, escritos en el test. Orden de los errores de §3.1. Árbol sin familia con `ActiveFilter` del concepto. `TermFilter` solo con `Term`, por los dos caminos.
4. Parser: tabla de `WildPattern` y `WildSegments` con `\\*`, `\*`, `\\\*`, `**`, `*` solo, `\"`, extremos y conjuntos mixtos; árbol a mano, y `Text` editado después del parseo.
5. Propiedad: para textos y patrones generados con el alfabeto `a b \ * "`, el resultado coincide con una expresión regular construida desde la gramática sin usar `WildSegments`.
6. Metamórficos: sin `active` equivale a `active = true`; en un bloque sin dialecto, `active = *` equivale a la unión de `true` y `false`.
7. Compatibilidad: un cliente que usa los tipos como clave de mapa compila contra v1.7.0 y contra el cambio.
8. `providertest`: descripción inactiva y descripción con barra invertida en `standard.yaml`, y sus casos. Sirven a otros proveedores, incluido el servidor.
9. Mutaciones, en una copia: quitar el valor por defecto; limitarlo a cada camino; aplicarlo también con `active = *`; buscar `active` en todas las cláusulas y no solo en las de descripción; no normalizar `Term`; enviarlo sin la declaración; modificar el árbol en vez de una copia; ignorar `WildPattern`; no decodificar `\\`; perder el patrón en los conjuntos; invertir la precedencia.

## 5. Fuera de alcance

- `wild` y los demás tipos de búsqueda en `{{ M … }}` (#47). Solo cambia que el valor de un `wild` de miembro conserva sus espacios.
- La gramática acepta `active = *`, pero no `active = "*"`, que es como lo escribe el texto de §6.8, ni la palabra `any` de la sintaxis larga. Ambas dan error de sintaxis.
- Que un proveedor compare acentos.

## 6. Criterio de salida

`make check` en verde, mutaciones detectadas, revisión de código de Codex y README, documentación del contrato y pruebas al día. Después, con aprobación aparte: PR, versión 1.8.0 y actualización en `gofhir/server`, cuyo adaptador pasa a leer `WildPattern` y deja de tener las descripciones inactivas como pérdida conocida.

## 7. Revisión del plan (Codex)

**Ronda 1, REQUEST_CHANGES.**

| Hallazgo | Resolución |
|---|---|
| un campo `[]string` rompe a quien use los tipos como clave de mapa | aceptado: campo de texto y función `WildSegments` |
| enviar `Active` a un proveedor sin la declaración puede dar resultados ajenos | aceptado: recibe las llamadas de hoy |
| un bloque solo de dialecto seguiría sin el valor por defecto | aceptado: la cláusula se agrega al bloque |
| precedencia si se edita `Text` tras el parseo | aceptado: §3.2 |
| `TermFilter.Term` sin `Terms` no restringe | aceptado en la ronda 2: el valor por defecto sí lo empeoraría |
| el fixture propuesto oculta la falta del valor por defecto | aceptado: §4.1 |

**Ronda 2, REQUEST_CHANGES.**

| Hallazgo | Resolución |
|---|---|
| la condición para agregar la cláusula no estaba dicha en el diseño | aceptado: §3.1, paso 1 |
| cambia qué error se informa primero | aceptado: documentado y con test |
| editar `Text` pierde la distinción | aceptado: §3.2 dice cómo editar sin pérdida; sin función nueva (corregido en la ronda 3) |
| los literales sin nombres de campo dejan de compilar | rechazado: §3.3 |
| `Term` sin `Terms` pasa de vacío a todo | aceptado: §3.1, paso 2 |

**Ronda 3, REQUEST_CHANGES.** Última permitida; no convergió. Quedan dos hallazgos de severidad media, sobre árboles armados o editados a mano. Lo demás quedó cerrado. El usuario aprobó estas resoluciones el 2026-12-28, sin otra ronda:

| Hallazgo | Resolución |
|---|---|
| §3.1, paso 2: normalizar `Term` cambia la respuesta de un proveedor sin declaraciones, que el plan promete igual | aceptado: el paso 2 usa la misma condición que el paso 1, copia el nodo y conserva `MatchType` |
| §3.2: con `Text` vacío, usar `WildPattern` revive un patrón que el usuario borró | aceptado: sin excepción para `Text` vacío; quien edita el caso ambiguo escribe los dos campos |

## 8. Revisión de código (Codex)

**Ronda 1, REQUEST_CHANGES.** Seis hallazgos, todos corregidos.

| Hallazgo | Resolución |
|---|---|
| los espacios junto a las comillas de `wild` se recortan, y el comodín nuevo lo vuelve un falso positivo | se conservan en `Text` y en `WildPattern`; el oráculo de la gramática ahora genera espacios |
| `WildPattern` con `\"` escrito a mano se aceptaba como si dijera `"` | la comparación con `Text` solo decodifica los dos escapes del patrón |
| ningún caso incluido probaba el valor por defecto sin `DescriptionRowMatcher` | caso nuevo de un término (160 casos) |
| el README no mencionaba la excepción del dialecto | agregada |
| conteo de casos con ids concretos | 124 |
| faltaba avisar de los literales sin nombres de campo | notas en `docs/releases/v1.8.0.md`; `CHANGELOG.md` lo escribe release-please |

**Ronda 2, APPROVE.** Sin hallazgos medios ni altos. Dos observaciones anteriores a este cambio, que no empeoran: `wild` en filtros de miembros (#47) y un término `wild` con el texto vaciado a mano, que el proveedor de referencia trata distinto en cada camino.

Verificación final: `go test -race ./...`, conformidad 160 de 160, `go vet` y `go mod tidy -diff`. El lint local (2.15.0) da cuatro avisos que también da en `main`; el CI usa la 2.11.3.
