# Atributos comparados con textos: conjuntos y escapes (#55)

**Estado:** implementado; código aprobado por Codex en la ronda 3 (§7). Plan v3 aprobado por el usuario el 2026-12-29 (§6). Rama `fix/concrete-string-sets`, base `main` 04be4e9 (con #54 integrado). Requisito de gofhir/server#816.

## 1. Qué está mal (ejecutado)

- `T = ("abc" "xyz")`: el parser descarta el conjunto y deja `attr.Value` nulo. No devuelve el concepto que tiene `"abc"`; con `!=` devuelve todo concepto que tenga el atributo, aunque su valor sea un número. Con `R` responde vacío en vez de rechazarse (#52).
- `T = "a\"b"`: el valor queda con la barra (`a\"b`), así que nunca coincide con el texto `a"b`.

## 2. Especificación (ECL 2.3, repo público, leída el 2026-12-29)

- Gramática: `eclAttribute = … stringComparisonOperator ws (concreteString / concreteStringSet)`; `concreteStringSet = "(" ws concreteString *(mws concreteString) ws ")"`.
- §5, `eclAttribute`: «the attribute value must match (or not match) the given typedSearchTerm or typedSearchTermSet». El texto quedó de una versión anterior; la gramática usa cadenas concretas.
- §6.2: «Concrete string values must match the string in the expression constraint exactly», distinguiendo mayúsculas.
- §5, `escapedChar`: «The double quotation mark and the back slash character must both be escaped within a string-based concrete value». La gramática también admite `\*`.
- Ningún ejemplo oficial usa un conjunto en un atributo. El significado se toma de los otros conjuntos del lenguaje, que esta librería ya aplica así (§6.8, `term = ("heart" "card")`; ejemplo 9.3.6, `effectiveTime != (…)`): `=` es alguno y `!=` es ninguno.

## 3. Diseño

1. **AST:** nodo nuevo `ast.StringSetValue{Values []string}`, también para un conjunto de un solo texto. Donde antes había nulo; ningún nodo existente cambia.
2. **Parser:** `visitAttribute` lee `Concretestringset()`. Los textos, sueltos o en conjunto, se decodifican **una sola vez** con `unescapeECLString(texto, false)`, sin recortar espacios.
   - **Ambigüedad de la gramática:** `"LOINC#1234-5"`, suelto o solo entre paréntesis, también es un identificador alternativo, y así se lee hoy. No cambia: es una forma válida y no hay regla en la especificación que prefiera la otra. Para comparar ese texto se escribe en un conjunto de dos o más, donde solo cabe la lectura de textos; repetir el mismo sirve. Queda documentado en el nodo del AST y con pruebas.
3. **Evaluador:** `isConcreteValue` reconoce el nodo, con lo que el rechazo de #52 lo cubre. Los dos caminos, sin llaves y en grupo, comparan contra una lista de textos: `=` si coincide con alguno, `!=` si con ninguno. Cuentan valores, como hoy: `!=` exige un valor de tipo texto que no esté en el conjunto. Solo se admiten `=` y `!=`; el camino en grupo también lo valida, para textos y booleanos. Hoy no lo hace: un AST a mano con `{ [0..0] T < "a" }` responde sin error.
4. **Contratos que se precisan**, en la documentación y en el PR:
   - `ConcreteValue.Value`: un texto se entrega decodificado, sin comillas ni escapes. Un proveedor que hoy entregue `a\"b` con la barra deja de coincidir.
   - `ast.StringValue.Value`: es el texto decodificado. Quien lo vuelva a escribir como ECL debe escapar `"` y `\`. Si el texto tiene la forma `alias#código`, debe escribirlo repetido en un conjunto, `("LOINC#*" "LOINC#*")`, o se leerá como identificador. En `gofhir/ecl` nadie lo hace.

Un conjunto vacío solo puede venir de un AST a mano: `=` no coincide con nada y `!=` con cualquier texto.

## 4. Pruebas

- Parser: un texto, varios, espacios y saltos de línea entre ellos, espacios dentro del texto, `\"`, `\\`, `\*`, comentarios entre textos.
- Evaluador, sin llaves y en grupo, en los tres modos de proveedor: `=`, `!=`, `[0..0]`, `[2..*]`; valores de tipo número, texto, booleano y concepto en el mismo atributo; mayúsculas distintas.
- Cardinalidad, sin llaves y dentro de un grupo: `[2..*] T = ("a" "a")` no incluye un concepto con un solo `"a"`; con los valores `"a"`, `"c"` y `#5`, `[1..1] T != ("a" "b")` cuenta exactamente uno.
- `"LOINC#1234-5"` suelto, solo en paréntesis y en un conjunto de dos, con un valor de texto y con un concepto identificado.
- Ida y vuelta: un texto `LOINC#*`, que se puede escribir `"LOINC#\*"`, reescrito según la documentación vuelve a leerse como el mismo texto; igual uno con `"` y `\`.
- AST a mano con `<` sobre un texto, un conjunto o un booleano: error, sin llaves y en grupo.
- `R T = ("a" "b")` se rechaza.
- Escapes: un valor guardado `a"b` coincide con `"a\"b"`; uno guardado con la barra, no. `("a\\*b")`, suelto y en conjunto, coincide con `a\*b` y no con `a*b`: detecta una doble decodificación.
- Equivalencia, solo con la cardinalidad por defecto: `T = ("a" "b")` es `T = "a" OR T = "b"`, y `T = ("a")` es `T = "a"`.
- Batería de conformidad: casos nuevos con su sección citada.
- Mutaciones: usar solo el primer texto; `!=` como «distinto de alguno»; no decodificar; no reconocer el nodo como valor concreto.

## 5. Criterio de salida

Los pasos de `make check` en verde con la versión de lint del CI. Sale en la v1.9.0 junto con #54.

## 6. Revisión adversarial (Codex)

**Ronda 1, REQUEST_CHANGES.** Cuatro hallazgos, todos aceptados: la ambigüedad con los identificadores alternativos se documenta y se prueba sin cambiar la lectura de hoy; la decodificación precisa dos contratos públicos; se agregan los casos que distinguen contar valores de contar alternativas, y la doble decodificación.

**Ronda 2, REQUEST_CHANGES.** Confirma que un conjunto de dos solo cabe como textos. Dos hallazgos, aceptados: la forma `alias#código` al reescribir un texto como ECL, y el operador sin validar en grupos.

**Ronda 3, REQUEST_CHANGES.** Última permitida. Da por cerrados los hallazgos anteriores y deja uno medio: un comentario con más de 100 paréntesis de apertura hace fallar el límite de anidamiento, que cuenta también los de los comentarios. Es anterior a este cambio, ocurre en cualquier expresión, sin conjuntos de textos, y da un error claro, no una respuesta equivocada. El usuario aprobó dejarlo fuera de alcance el 2026-12-29.

## 7. Revisión del código (Codex)

**Ronda 1, REQUEST_CHANGES.** Cuatro hallazgos aceptados: el operador se valida antes de evaluar el foco, porque con un foco vacío no daba error; los textos de un conjunto se buscan en un mapa, porque una expresión de 1 MiB admite más de 200.000; pruebas con el mismo texto en otro tipo de atributo; y la documentación de `ast.StringValue`, que también usan los filtros de miembros, sin decodificar.

Dos descartados por ser anteriores a este cambio:

- `gofhir-ecl explain` muestra solo el tipo del nodo para cualquier literal, no solo para los conjuntos.
- Una expresión anidada en el nombre o el valor de un atributo se valida al evaluarla, así que con un foco vacío no da error. Es el comportamiento documentado de #54, y la respuesta vacía es correcta.

**Ronda 2, REQUEST_CHANGES.** Da por cerrados los cuatro hallazgos y no disputa los dos descartados. Dos nuevos:

- Aceptado (bajo): el comentario de `ast.StringValue` no mencionaba las comparaciones de fecha en los filtros de miembros.
- Descartado (medio): un puntero nulo tipado, `(*ast.StringSetValue)(nil)`, en un AST a mano produce un pánico. Ejecutado: pasa igual con los once tipos de nodo probados (`ConceptRef`, `And`, `Nested`, `DescendantOf`, `Refined`, los cuatro literales anteriores…), dentro y fuera de un atributo. Es una convención previa de toda la librería; validar un solo tipo no la cambia.

**Ronda 3, APPROVE.** Sin hallazgos nuevos de severidad media o mayor. Señala un defecto anterior, ya registrado en #47: los conjuntos de textos en los filtros de miembros (`{{ M mapTarget = ("a" "b") }}`) responden vacío sin error.
