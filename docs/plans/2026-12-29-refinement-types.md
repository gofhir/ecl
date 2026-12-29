# Refinamientos: tipos de atributo al proveedor e inverso con valor concreto (#52, #53)

**Estado:** v3, aprobado por Codex en la ronda 3 (§6). Implementado; revisión de código en §7. Rama `fix/refinement-types`, base `main` 1e5a845 (v1.8.0). Requisito de gofhir/server#816.

## 1. Qué está mal (ejecutado sobre v1.8.0)

- **#52.** `* : R T = #5` devuelve los conceptos que *tienen* el valor 5. `filterByAttribute` envía los valores concretos a `filterByConcreteValue` antes de mirar `attr.Reverse`.
- **#53, memoria.** `PropertiesByGroupBatch` no recibe los tipos. Con 370.000 conceptos y 1,5 millones de atributos en PostgreSQL, `* : T = V` usa 436 MB; pidiendo solo `T`, 73 MB.
- **#53, tiempo.** `* : * = #5` recorre todos los tipos por cada concepto: 0,2 s con 5.000, 0,9 s con 10.000, 3,5 s con 20.000.

## 2. Especificación (ECL 2.3, repo público, leída el 2026-12-29)

- §6.2, atributos inversos: seleccionan «the destination concept of a relationship and constrain the source concept to a given attribute value». El origen es un concepto, así que ningún literal puede cumplir.
- La gramática (`eclAttribute`) sí admite `R` con un valor concreto. Por eso no es un error de sintaxis: se rechaza al evaluar con `ErrUnsupportedFeature`, como `R` dentro de un grupo.
- §6.3: `[0..0]` cuenta cero coincidencias, también en grupos que no tienen el atributo.

## 3. Diseño

1. **Inverso con valor concreto:** se rechaza al empezar a evaluar el refinamiento (`*ast.Refined`), recorriendo todo su árbol antes de evaluar el foco. Así el error no depende de los datos: también sale con un foco vacío o cuando una cláusula anterior ya vació el resultado.
   - Recorre las cláusulas **de ese refinamiento**: atributos, grupos, paréntesis, conjunciones y disyunciones. Lee los campos antiguos `Ungrouped` y `Attrs` solo cuando su `AttrSet` es nulo, igual que el evaluador, y salta los nodos nulos.
   - Mira cada atributo por separado: `attr.Reverse` y valor concreto en el mismo atributo. `R T = (* : U = #5)` sigue siendo válida.
   - No entra en las expresiones que hacen de nombre o de valor. Son otro refinamiento, que se valida cuando se evalúa, como el resto de las formas no soportadas. Si el foco es vacío no se evalúan, y vacío es la respuesta correcta.
2. **Capacidad opcional nueva:**

   ```go
   type TypedPropertiesProvider interface {
       PropertiesByGroupOfTypes(ctx context.Context, conceptIDs []string, typeIDs Set) (map[string]map[int][]Relationship, error)
   }
   ```

   Mismo resultado que `PropertiesByGroup`, limitado a esos tipos; un grupo o concepto sin ninguno puede faltar. `typeIDs` nunca es nulo; vacío es ninguno. **Cuando no se pueden limitar los tipos, el evaluador no la llama:** usa `BatchPropertiesProvider` o `PropertiesByGroup`, como hoy. Por eso conviene implementar las dos. Sin ella, todo sigue como hoy.
3. **Cuándo se usa:**
   - Atributo sin llaves: siempre. Solo cuentan las filas de su tipo, y un concepto sin filas da cero.
   - Grupo: la unión de los tipos de sus cláusulas, **solo si un grupo vacío no cumple la condición** (`groupSatisfiesSet(nil, tree)` es falso). Si la cumple, como `{ [0..0] T = V }`, un grupo que solo tiene otros tipos también cuenta, y hay que verlo: sigue el camino de hoy.
   - Si el nombre de alguna cláusula es `*`: sigue el camino de hoy, porque no hay nada que limitar.
   - El evaluador sigue comprobando el tipo de cada fila.
4. **Valores concretos:** por cada concepto **del foco**, se recorren los que devolvió el proveedor y se descartan los de un tipo no pedido. Un concepto que no viene en la respuesta cuenta cero, así que sigue cumpliendo `[0..0] T = #5`.

La consulta de valores concretos y la inversa siguen recibiendo la lista de tipos evaluada, igual que hoy.

No cambia ninguna respuesta, salvo #52. Fuera de alcance: proveedores sin lote, que por firma siguen haciendo una llamada por concepto y tipo.

## 4. Pruebas

- #52: `=`, `!=`, comparación numérica, cadena y cardinalidad; con y sin capacidades; foco vacío, conjunción ya vacía, dentro de una disyunción, de un paréntesis y de un grupo.
- Siguen respondiendo: `R T = (* : U = #5)`; un AST a mano con la forma inválida en un campo antiguo que `AttrSet` tapa, y un grupo nulo. El mismo AST sin `AttrSet` se rechaza.
- `[0..0] T = #5` con un proveedor que omite los conceptos sin valores: los incluye.
- **Equivalencia:** toda la batería de conformidad y los tests metamórficos dan lo mismo con la capacidad, solo con lote y sin ninguna.
- Grupos: `{ [0..0] T = V }`, `[0..0] { T = V }`, `[2..*] { [0..0] T = V }`, `{ [0..0] T = V OR U = W }`, y un grupo que solo tiene otros tipos.
- Un concepto con una clave de grupo sin filas (`{0:[…], 1:[]}`): mismo resultado que hoy.
- Proveedor espía: qué método se llama y con qué tipos en cada forma. Cada modo de prueba comprueba qué capacidades expone.
- Proveedor que devuelve tipos de más: no cambian el resultado.
- `providertest.VerifyContract`: la capacidad nueva coincide con `PropertiesByGroup` filtrado, comparando las filas de cada grupo con su contenido y repeticiones, no solo la cantidad; con un subconjunto de tipos y con ninguno. La misma comparación por contenido reemplaza a la de cantidad en `BatchPropertiesProvider`. El proveedor de la batería la implementa y `WithoutRowMatcher` la reenvía.
- Costo: benchmark de `* : * = #5` con 5.000 y 20.000 conceptos y un proveedor propio que responde solo lo que existe (el de la batería es cuadrático por sí mismo); debe crecer en proporción.
- Mutaciones: quitar la condición del grupo vacío; pasar solo los tipos de la primera cláusula; no comprobar el tipo al recorrer valores; quitar el rechazo de #52.

## 5. Criterio de salida

`make check` y `make check-upstream` en verde. Es un cambio compatible: v1.9.0.

## 6. Revisión adversarial (Codex)

**Ronda 1, REQUEST_CHANGES.** Seis hallazgos, todos aceptados.

| Hallazgo | Resolución |
|---|---|
| tipos nulos en las consultas de valores concretos e inversa perderían resultados | §3: esas consultas no cambian |
| con tipos nulos, omitir un grupo sin filas cambia `{ [0..0] T = V }` | la interfaz nueva no acepta nulo: ese caso usa el camino de hoy |
| el rechazo de #52 dependería de los datos | §3.1: se valida el árbol completo antes de evaluar |
| envoltorios que ocultan o exponen la capacidad | §4: reenvío explícito y comprobación por modo |
| el contrato compara cantidades, no contenido | §4 |
| el proveedor de la batería es cuadrático y ensucia el benchmark | §4: proveedor propio |

**Ronda 2, REQUEST_CHANGES.** Cuatro hallazgos.

| Hallazgo | Resolución |
|---|---|
| la validación previa no entra en el nombre ni en el valor de un atributo | rechazado: §3.1. No hay respuesta equivocada: con foco vacío, vacío es lo correcto, y con foco se rechaza |
| leer campos antiguos tapados por `AttrSet` rechaza una consulta válida | aceptado: §3.1 |
| el rechazo debe mirar un solo atributo a la vez | aceptado: §3.1 |
| recorrer solo los conceptos devueltos perdería `[0..0] T = #5` | aceptado: §3.4 |

**Ronda 3, APPROVE.** Confirma con ejecuciones que el rechazo de la ronda 2 es correcto.

## 7. Revisión de código (Codex)

**Ronda 1, REQUEST_CHANGES.** Seis hallazgos.

| Hallazgo | Resolución |
|---|---|
| `R T = ("abc" "xyz")` responde vacío en vez de rechazarse | confirmado, pero la causa es anterior y más amplia: el parser descarta el conjunto de cadenas, así que también falla `T = ("abc" "xyz")`. Issue aparte |
| el contrato acepta un lote que omite un grupo vacío | corregido: mismas claves de grupo en ambos sentidos |
| el contrato nunca pide más de un tipo a la vez si hay dos | corregido: también se piden todos juntos |
| se calcula la unión de tipos aunque el proveedor no la use | corregido |
| el proveedor de la batería repite filas con un id repetido | corregido |
| ninguna prueba detecta que el rechazo pase a después del foco | corregido: proveedor espía |

**Ronda 2, REQUEST_CHANGES.** Dos hallazgos, corregidos: el contrato compara contra una copia propia, porque un proveedor que filtra sus mapas alteraba también lo esperado; y se busca un `*` en todas las cláusulas antes de unir los tipos.

**Ronda 3, REQUEST_CHANGES.** Última permitida; un hallazgo medio, en el contrato y no en el evaluador: el lote sin filtrar se comparaba después de que el proveedor pudiera modificar sus filas. Corregido como propuso la revisión y comprobado con un proveedor que las modifica: el contrato ahora falla. Esta corrección no pasó por otra ronda.
